package usecase

import (
	"context"
	"fmt"
	"strings"
	"time"

	"xquakshell/internal/domain"
)

type SettingsService struct {
	vaultRepo domain.VaultRepository
	lockout   domain.LockoutManager
	pingMgr   *PingManager
}

func NewSettingsService(vault domain.VaultRepository, lockout domain.LockoutManager, ping *PingManager) *SettingsService {
	return &SettingsService{vaultRepo: vault, lockout: lockout, pingMgr: ping}
}

// GetSettings returns the effective application settings with defaults applied.
func (s *SettingsService) GetSettings() (domain.AppSettings, error) {
	data, err := s.vaultRepo.GetData()
	if err != nil {
		return domain.AppSettings{}, err
	}
	if data.Settings == nil {
		return defaultAppSettings(), nil
	}
	return normalizeSettings(*data.Settings), nil
}

// SaveSettings validates, normalizes, and persists settings, then applies
// lockout and ping manager updates. Ping restart (with event callback) must be
// triggered by the caller after this method returns.
func (s *SettingsService) SaveSettings(ctx context.Context, settings domain.AppSettings) error {
	normalized := normalizeSettings(settings)
	if err := s.vaultRepo.UpdateData(ctx, func(data *domain.VaultData) error {
		if data.Settings == nil {
			data.Settings = &domain.AppSettings{}
		}
		// The settings dialog does not own all of AppSettings, and this is a whole-struct
		// assignment. Plugin trust and the capability grants are established elsewhere — through
		// install-time consent prompts — and never travel in AppSettingsDTO, so without carrying
		// them across, changing the theme silently cleared RequireSignedPlugins, every granted
		// capability, and the disabled-plugin list. Embed is here for the same reason.
		normalized.Plugins = data.Settings.Plugins
		normalized.Embed = data.Settings.Embed
		// AI is carried across for a different reason than the two above. The dialog may show this
		// section, but lowering the confirmation policy has to cost the master password, and
		// SaveSettings has no password parameter to check — so if this save wrote AI, weakening the
		// policy would be one DTO field away with no re-auth anywhere in the call. The only writer
		// of the section is SaveAISettings, which does check.
		normalized.AI = data.Settings.AI
		*data.Settings = normalized
		return nil
	}); err != nil {
		return err
	}

	if s.lockout != nil {
		s.lockout.UpdateSettings(normalized.Lockout)
	}
	if s.pingMgr != nil {
		s.pingMgr.UpdateSettings(normalized.Ping)
	}
	return nil
}

// SavePluginSettings persists the plugin section on its own.
//
// It exists because SaveSettings deliberately refuses to write that section: the settings dialog
// does not own it, so SaveSettings carries the stored copy across to stop a theme change from
// clearing every capability grant. The consequence was that the one handler which DOES own the
// section could not write it either — SavePluginSettings assembled its struct and SaveSettings
// discarded it, so "require signed plugins" silently never persisted.
//
// The caller is responsible for merging: this writes what it is given, and what it is given must
// already carry the fields the caller does not own.
//
// masterPassword is required only when the change weakens the trust anchor (see
// domain.PluginTrustWeakened) and is ignored otherwise. The gate lives here rather than in the
// handler because the handler is one caller of many that could appear: this section holds the
// root of trust for plugin signatures and the sandbox opt-out, and a check that a second caller
// can forget to make is not a check.
func (s *SettingsService) SavePluginSettings(ctx context.Context, plugins domain.PluginSettings, masterPassword string) error {
	current, err := s.GetSettings()
	if err != nil {
		return err
	}
	if domain.PluginTrustWeakened(current.Plugins, plugins) {
		// The underlying error is dropped on purpose: a wrong password and a locked vault must
		// look identical from the bridge, or this becomes a master-password oracle.
		if err := s.vaultRepo.VerifyMasterPassword(ctx, masterPassword); err != nil {
			return domain.ErrPluginTrustReauthRequired
		}
	}
	return s.vaultRepo.UpdateData(ctx, func(data *domain.VaultData) error {
		if data.Settings == nil {
			defaults := defaultAppSettings()
			data.Settings = &defaults
		}
		data.Settings.Plugins = plugins
		return nil
	})
}

// SaveAISettings persists the AI section, and it is the only writer of it: SaveSettings carries the
// stored copy across rather than taking the dialog's, because this section decides how much an agent
// may do without anybody being asked, and the generic save has no way to check a password.
//
// masterPassword is required only when the incoming section asks the user to confirm less than the
// stored one does (see domain.AISettings.WeakensConfirmation) and is ignored otherwise, so tightening
// the policy stays a one-click change. The gate lives here rather than in a handler for the same
// reason the plugin-trust gate does: it is the property of the write, not of one caller.
func (s *SettingsService) SaveAISettings(ctx context.Context, ai domain.AISettings, masterPassword string) error {
	current, err := s.GetSettings()
	if err != nil {
		return err
	}
	normalized := ai.Normalized()
	if normalized.WeakensConfirmation(current.AI) {
		// The underlying error is dropped on purpose, as in SavePluginSettings: a wrong password
		// and a locked vault must look identical from the bridge, or this becomes a
		// master-password oracle.
		if err := s.vaultRepo.VerifyMasterPassword(ctx, masterPassword); err != nil {
			return domain.ErrAIReauthRequired
		}
	}
	return s.vaultRepo.UpdateData(ctx, func(data *domain.VaultData) error {
		if data.Settings == nil {
			defaults := defaultAppSettings()
			data.Settings = &defaults
		}
		data.Settings.AI = normalized
		return nil
	})
}

// SetAIKey writes the key that authorizes the user-configured endpoint. An empty key clears it: a
// save from a dialog with an empty key field means the user deleted the credential, and leaving the
// old bytes behind would keep dialing with a key the user believes is gone.
//
// There is no getter to match, deliberately. The key is write-only across the bridge, exactly like a
// connection secret, and AICreds is reachable only from inside the process.
func (s *SettingsService) SetAIKey(ctx context.Context, key string) error {
	return s.vaultRepo.UpdateData(ctx, func(data *domain.VaultData) error {
		if key == "" {
			data.AIKey = nil
			return nil
		}
		data.AIKey = []byte(key)
		return nil
	})
}

// AICreds assembles the endpoint configuration and the key for one model turn, which is the only way
// the key leaves the vault document. It composes settings and vault data rather than storing either,
// so a settings save and a key rotation cannot leave the two halves out of step.
//
// A missing key is reported as ErrAINotEnabled with the reason spelled out: the chat panel relays
// this text, and "AI operations are disabled" alone would send the user to the master switch rather
// than to the key field.
func (s *SettingsService) AICreds() (domain.AICreds, error) {
	settings, err := s.GetSettings()
	if err != nil {
		return domain.AICreds{}, err
	}
	data, err := s.vaultRepo.GetData()
	if err != nil {
		return domain.AICreds{}, err
	}
	if len(data.AIKey) == 0 {
		return domain.AICreds{}, fmt.Errorf("%w: no API key configured", domain.ErrAINotEnabled)
	}
	return domain.AICreds{
		Dialect: settings.AI.Dialect,
		BaseURL: settings.AI.BaseURL,
		APIKey:  string(data.AIKey),
		Model:   settings.AI.Model,
	}, nil
}

// defaultAppSettings returns factory defaults for a fresh vault.
func defaultAppSettings() domain.AppSettings {
	lockout := domain.DefaultLockoutSettings()
	terminal := domain.DefaultTerminalSettings()
	ping := domain.DefaultPingSettings()
	transfer := domain.DefaultTransferSettings()
	hotkeys := domain.DefaultSessionHotkeysSettings()
	return domain.AppSettings{
		Lockout:  lockout,
		Terminal: terminal,
		Theme:    "dark",
		Language: domain.DefaultLocale,
		Ping:     ping,
		Transfer: domain.TransferSettings{
			SpeedLimitKbps:       transfer.SpeedLimitKbps,
			ConnectionTimeoutSec: transfer.ConnectionTimeoutSec,
			MaxConcurrent:        transfer.MaxConcurrent,
		},
		SessionHotkeys: hotkeys,
		LocalTerminal:  domain.DefaultLocalTerminalSettings(),
		TerminalTools:  domain.DefaultTerminalToolsSettings(),
		AuditLog:       domain.DefaultAuditLogSettings(),
		AI:             domain.DefaultAISettings(),
		UIScalePercent: 100,
		TabCloseButton: domain.TabCloseOnHover,
		Debug:          domain.DefaultDebugSettings(),
		// GetSettings returns this whole struct for a vault with no stored settings, and the
		// install path reads RequireSignedPlugins straight off it. Leaving the section zero here
		// meant a fresh vault reported "unsigned plugins are fine" no matter what
		// DefaultPluginSettings says.
		Plugins: domain.DefaultPluginSettings(),
	}
}

const (
	// maxConcurrentTransfers and maxTransferConnectionTimeoutSec mirror the bounds the settings
	// dialog puts on its number inputs. Keeping the same numbers means no existing configuration
	// changes; enforcing them here means the bound holds for a caller that never opened the dialog.
	maxConcurrentTransfers          = 16
	maxTransferConnectionTimeoutSec = 300
)

// normalizeSettings fills in missing/invalid values with sensible defaults.
func normalizeSettings(s domain.AppSettings) domain.AppSettings {
	// Both of these carried a floor and no ceiling, unlike every other numeric setting in this
	// function. The ceilings are the ones the settings dialog already offers - min/max on a number
	// input - and that is the point: an HTML attribute constrains the dialog, not the RPC behind
	// it, so anything reaching the Wails bridge could write whatever it liked. MaxConcurrent
	// becomes the transfer slot count directly, so a large one is that many concurrent SFTP
	// operations with their goroutines and buffers.
	if s.Transfer.ConnectionTimeoutSec <= 0 {
		s.Transfer.ConnectionTimeoutSec = 15
	}
	if s.Transfer.ConnectionTimeoutSec > maxTransferConnectionTimeoutSec {
		s.Transfer.ConnectionTimeoutSec = maxTransferConnectionTimeoutSec
	}
	if s.Transfer.MaxConcurrent <= 0 {
		s.Transfer.MaxConcurrent = 4
	}
	if s.Transfer.MaxConcurrent > maxConcurrentTransfers {
		s.Transfer.MaxConcurrent = maxConcurrentTransfers
	}

	s.Language = domain.NormalizeLocaleCode(s.Language)

	defHotkeys := domain.DefaultSessionHotkeysSettings()
	if strings.TrimSpace(s.SessionHotkeys.Create) == "" {
		s.SessionHotkeys.Create = defHotkeys.Create
	}
	if strings.TrimSpace(s.SessionHotkeys.Next) == "" {
		s.SessionHotkeys.Next = defHotkeys.Next
	}
	if strings.TrimSpace(s.SessionHotkeys.Prev) == "" {
		s.SessionHotkeys.Prev = defHotkeys.Prev
	}
	if strings.TrimSpace(s.SessionHotkeys.Close) == "" {
		s.SessionHotkeys.Close = defHotkeys.Close
	}

	// An empty ShellID is meaningful and is left alone: it means "this platform's default",
	// resolved when a terminal opens. Only the hotkey needs filling, because an empty binding
	// would silently remove the shortcut rather than restore it.
	if strings.TrimSpace(s.LocalTerminal.OpenHotkey) == "" {
		s.LocalTerminal.OpenHotkey = domain.DefaultLocalTerminalSettings().OpenHotkey
	}
	s.TerminalTools = s.TerminalTools.WithDefaults()

	if s.Ping.Mode != domain.PingModeInterval && s.Ping.Mode != domain.PingModeOnChange {
		s.Ping.Mode = domain.PingModeInterval
	}
	if s.Ping.IntervalSeconds < 1 {
		s.Ping.IntervalSeconds = 5
	}
	if s.Ping.MaxConcurrent <= 0 {
		s.Ping.MaxConcurrent = 16
	}
	if s.Ping.MaxConcurrent > 64 {
		s.Ping.MaxConcurrent = 64
	}

	if s.Lockout.IdleTimeout < time.Minute {
		s.Lockout.IdleTimeout = domain.DefaultLockoutSettings().IdleTimeout
	}

	defAudit := domain.DefaultAuditLogSettings()
	if s.AuditLog.RetentionMode != domain.AuditRetentionByDays && s.AuditLog.RetentionMode != domain.AuditRetentionByCount {
		s.AuditLog.RetentionMode = defAudit.RetentionMode
	}
	if s.AuditLog.RetentionDays <= 0 {
		s.AuditLog.RetentionDays = defAudit.RetentionDays
	}
	if s.AuditLog.RetentionDays > 365 {
		s.AuditLog.RetentionDays = 365
	}
	if s.AuditLog.RetentionCount <= 0 {
		s.AuditLog.RetentionCount = defAudit.RetentionCount
	}
	if s.AuditLog.RetentionCount > 10000 {
		s.AuditLog.RetentionCount = 10000
	}

	if s.UIScalePercent <= 0 {
		s.UIScalePercent = 100
	}
	if s.UIScalePercent < 75 {
		s.UIScalePercent = 75
	}
	if s.UIScalePercent > 200 {
		s.UIScalePercent = 200
	}
	s.TabCloseButton = domain.NormalizeTabCloseButton(s.TabCloseButton)

	// The AI section may be absent altogether — every vault written before the feature exists has
	// no such field — and a value that no arm of the broker's policy switch matches is worse than
	// an absent one. Normalized is the single place that decides what such a value means, and it
	// has to be decided before settings reach anything that acts on them.
	s.AI = s.AI.Normalized()

	return s
}
