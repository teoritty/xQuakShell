package wails

import (
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/usecase"
)

type LocalNodeDTO struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

type AppSettingsDTO struct {
	LockoutEnabled              bool     `json:"lockoutEnabled"`
	LockoutIdleMinutes          int      `json:"lockoutIdleMinutes"`
	LockOnMinimize              bool     `json:"lockOnMinimize"`
	TerminalFontFamily          string   `json:"terminalFontFamily"`
	TerminalFontSize            int      `json:"terminalFontSize"`
	TerminalFontColor           string   `json:"terminalFontColor"`
	Theme                       string   `json:"theme"`
	Language                    string   `json:"language"`
	UIScalePercent              int      `json:"uiScalePercent"`
	TabCloseButton              string   `json:"tabCloseButton"`
	PingEnabled                 bool     `json:"pingEnabled"`
	PingMode                    string   `json:"pingMode"`
	PingIntervalSeconds         int      `json:"pingIntervalSeconds"`
	PingIntervalMin             int      `json:"pingIntervalMin"`
	MaxConcurrentPings          int      `json:"maxConcurrentPings"`
	ExternalEditorPath          string   `json:"externalEditorPath"`
	TransferSpeedLimitKbps      int      `json:"transferSpeedLimitKbps"`
	ConnectionTimeoutSeconds    int      `json:"connectionTimeoutSeconds"`
	MaxConcurrentTransfers      int      `json:"maxConcurrentTransfers"`
	DefaultUploadExistsAction   string   `json:"defaultUploadExistsAction"`
	DefaultDownloadExistsAction string   `json:"defaultDownloadExistsAction"`
	SessionHotkeyCreate         string   `json:"sessionHotkeyCreate"`
	SessionHotkeyNext           string   `json:"sessionHotkeyNext"`
	SessionHotkeyPrev           string   `json:"sessionHotkeyPrev"`
	SessionHotkeyClose          string   `json:"sessionHotkeyClose"`
	LocalTerminalShellID        string   `json:"localTerminalShellId"`
	LocalTerminalHotkey         string   `json:"localTerminalHotkey"`
	TerminalSearchHotkey        string   `json:"terminalSearchHotkey"`
	MultiInputHotkey            string   `json:"multiInputHotkey"`
	MultiInputStopHotkey        string   `json:"multiInputStopHotkey"`
	AuditLogEnabled             bool     `json:"auditLogEnabled"`
	AuditRetentionMode          string   `json:"auditRetentionMode"`
	AuditRetentionDays          int      `json:"auditRetentionDays"`
	AuditRetentionCount         int      `json:"auditRetentionCount"`
	AuditShowUsername           bool     `json:"auditShowUsername"`
	AuditShowConnection         bool     `json:"auditShowConnection"`
	DebugLogWindowEnabled       bool     `json:"debugLogWindowEnabled"`
	DebugLogLevel               string   `json:"debugLogLevel"`
	UpdateCheckOnStartup        bool     `json:"updateCheckOnStartup"`
	AutoReconnect               bool     `json:"autoReconnect"`
	PreserveTerminalContext     bool     `json:"preserveTerminalContext"`
	AIEnabled                   bool     `json:"aiEnabled"`
	AIDialect                   string   `json:"aiDialect"`
	AIConfirmationMode          string   `json:"aiConfirmationMode"`
	AIChatScope                 string   `json:"aiChatScope"`
	AIAllowNewConnections       bool     `json:"aiAllowNewConnections"`
	AIMCPRootEnabled            bool     `json:"aiMcpRootEnabled"`
	AIBaseURL                   string   `json:"aiBaseUrl"`
	AIModel                     string   `json:"aiModel"`
	AIGuardModel                string   `json:"aiGuardModel"`
	AIHistoryRetentionDays      int      `json:"aiHistoryRetentionDays"`
	AISystemPrompt              string   `json:"aiSystemPrompt"`
	AIAlwaysConfirmCommands     []string `json:"aiAlwaysConfirmCommands"`
	// What the dialog may learn about the endpoint key: that one is set, and a tail short enough to
	// tell two keys apart. These are computed from the vault by AIKeyHint, and the key itself has no
	// field here at all — AppSettings round-trips through this struct, so a credential field in it
	// would be a credential sent back to the frontend.
	AIKeySet  bool   `json:"aiKeySet"`
	AIKeyHint string `json:"aiKeyHint"`
}

type PuTTYSessionDTO struct {
	Name     string `json:"name"`
	HostName string `json:"hostName"`
	Port     int    `json:"port"`
	UserName string `json:"userName"`
}

func puttySessionsToDTO(sessions []usecase.PuTTYSessionPreview) []PuTTYSessionDTO {
	result := make([]PuTTYSessionDTO, len(sessions))
	for i, s := range sessions {
		result[i] = PuTTYSessionDTO{
			Name:     s.Name,
			HostName: s.HostName,
			Port:     s.Port,
			UserName: s.UserName,
		}
	}
	return result
}

func AppSettingsToDTO(s domain.AppSettings) AppSettingsDTO {
	return AppSettingsDTO{
		LockoutEnabled:              s.Lockout.Enabled,
		LockoutIdleMinutes:          int(s.Lockout.IdleTimeout.Minutes()),
		LockOnMinimize:              s.Lockout.LockOnMinimize,
		TerminalFontFamily:          s.Terminal.FontFamily,
		TerminalFontSize:            s.Terminal.FontSize,
		TerminalFontColor:           s.Terminal.FontColor,
		Theme:                       s.Theme,
		Language:                    s.Language,
		UIScalePercent:              s.UIScalePercent,
		TabCloseButton:              domain.NormalizeTabCloseButton(s.TabCloseButton),
		PingEnabled:                 s.Ping.Enabled,
		PingMode:                    s.Ping.Mode,
		PingIntervalSeconds:         s.Ping.EffectiveIntervalSeconds(),
		MaxConcurrentPings:          s.Ping.EffectiveMaxConcurrent(),
		ExternalEditorPath:          s.ExternalEditorPath,
		TransferSpeedLimitKbps:      s.Transfer.SpeedLimitKbps,
		ConnectionTimeoutSeconds:    s.Transfer.ConnectionTimeoutSec,
		MaxConcurrentTransfers:      s.Transfer.MaxConcurrent,
		DefaultUploadExistsAction:   s.Transfer.DefaultUploadExistsAction,
		DefaultDownloadExistsAction: s.Transfer.DefaultDownloadExistsAction,
		SessionHotkeyCreate:         s.SessionHotkeys.Create,
		SessionHotkeyNext:           s.SessionHotkeys.Next,
		SessionHotkeyPrev:           s.SessionHotkeys.Prev,
		SessionHotkeyClose:          s.SessionHotkeys.Close,
		LocalTerminalShellID:        s.LocalTerminal.ShellID,
		LocalTerminalHotkey:         s.LocalTerminal.OpenHotkey,
		TerminalSearchHotkey:        s.TerminalTools.SearchHotkey,
		MultiInputHotkey:            s.TerminalTools.MultiInputHotkey,
		MultiInputStopHotkey:        s.TerminalTools.MultiInputStopHotkey,
		AuditLogEnabled:             s.AuditLog.Enabled,
		AuditRetentionMode:          string(s.AuditLog.RetentionMode),
		AuditRetentionDays:          s.AuditLog.RetentionDays,
		AuditRetentionCount:         s.AuditLog.RetentionCount,
		AuditShowUsername:           s.AuditLog.ShowUsername,
		AuditShowConnection:         s.AuditLog.ShowConnection,
		DebugLogWindowEnabled:       s.Debug.LogWindowEnabled,
		DebugLogLevel:               s.Debug.LogLevel,
		// Resolved through the accessor: the stored tri-state is a backend concern, and the
		// checkbox has only two positions.
		UpdateCheckOnStartup:    s.Updates.StartupCheckEnabled(),
		AutoReconnect:           s.Reconnect.AutoReconnectEnabled(),
		PreserveTerminalContext: s.Reconnect.PreserveContextEnabled(),
		AIEnabled:               s.AI.Enabled,
		AIDialect:               s.AI.Dialect,
		AIConfirmationMode:      s.AI.ConfirmationMode,
		AIChatScope:             s.AI.ChatScope,
		AIAllowNewConnections:   s.AI.AllowNewConnections,
		AIMCPRootEnabled:        s.AI.MCPRootEnabled,
		AIBaseURL:               s.AI.BaseURL,
		AIModel:                 s.AI.Model,
		AIGuardModel:            s.AI.GuardModel,
		AIHistoryRetentionDays:  s.AI.HistoryRetentionDays,
		AISystemPrompt:          s.AI.SystemPrompt,
		AIAlwaysConfirmCommands: s.AI.AlwaysConfirmCommands,
		// AIKeySet and AIKeyHint are left zero here: AppSettings has no key to report, and a
		// caller that wants them reads them from the vault through AIKeyHint.
	}
}

func DTOToAppSettings(dto AppSettingsDTO) domain.AppSettings {
	return domain.AppSettings{
		Lockout: domain.LockoutSettings{
			Enabled:        dto.LockoutEnabled,
			IdleTimeout:    time.Duration(dto.LockoutIdleMinutes) * time.Minute,
			LockOnMinimize: dto.LockOnMinimize,
		},
		Terminal: domain.TerminalSettings{
			FontFamily: dto.TerminalFontFamily,
			FontSize:   dto.TerminalFontSize,
			FontColor:  dto.TerminalFontColor,
		},
		Theme:          dto.Theme,
		Language:       dto.Language,
		UIScalePercent: dto.UIScalePercent,
		TabCloseButton: dto.TabCloseButton,
		Ping: domain.PingSettings{
			Enabled:         dto.PingEnabled,
			Mode:            dto.PingMode,
			IntervalSeconds: dto.PingIntervalSeconds,
			MaxConcurrent:   dto.MaxConcurrentPings,
		},
		ExternalEditorPath: dto.ExternalEditorPath,
		Transfer: domain.TransferSettings{
			SpeedLimitKbps:              dto.TransferSpeedLimitKbps,
			ConnectionTimeoutSec:        dto.ConnectionTimeoutSeconds,
			MaxConcurrent:               dto.MaxConcurrentTransfers,
			DefaultUploadExistsAction:   dto.DefaultUploadExistsAction,
			DefaultDownloadExistsAction: dto.DefaultDownloadExistsAction,
		},
		LocalTerminal: domain.LocalTerminalSettings{
			ShellID:    dto.LocalTerminalShellID,
			OpenHotkey: dto.LocalTerminalHotkey,
		},
		TerminalTools: domain.TerminalToolsSettings{
			SearchHotkey:         dto.TerminalSearchHotkey,
			MultiInputHotkey:     dto.MultiInputHotkey,
			MultiInputStopHotkey: dto.MultiInputStopHotkey,
		},
		SessionHotkeys: domain.SessionHotkeysSettings{
			Create: dto.SessionHotkeyCreate,
			Next:   dto.SessionHotkeyNext,
			Prev:   dto.SessionHotkeyPrev,
			Close:  dto.SessionHotkeyClose,
		},
		AuditLog: domain.AuditLogSettings{
			Enabled:        dto.AuditLogEnabled,
			RetentionMode:  domain.AuditRetentionMode(dto.AuditRetentionMode),
			RetentionDays:  dto.AuditRetentionDays,
			RetentionCount: dto.AuditRetentionCount,
			ShowUsername:   dto.AuditShowUsername,
			ShowConnection: dto.AuditShowConnection,
		},
		Debug: domain.DebugSettings{
			LogWindowEnabled: dto.DebugLogWindowEnabled,
			LogLevel:         dto.DebugLogLevel,
		},
		// Once the dialog has been saved the choice is explicit either way, so the pointer is
		// always set from here on and "never configured" only ever describes an older vault.
		Updates: domain.UpdateSettings{CheckOnStartup: &dto.UpdateCheckOnStartup},
		Reconnect: domain.ReconnectSettings{
			AutoReconnect:   &dto.AutoReconnect,
			PreserveContext: &dto.PreserveTerminalContext,
		},
		// Mapped so the round-trip is honest and the dialog sees its own values back. Saving
		// through this shape does not change the section: SettingsService.SaveSettings carries the
		// stored copy across, and only SaveAISettings writes it, because a weakening change there
		// has to be paid for with the master password and this path has none.
		AI: domain.AISettings{
			Enabled:               dto.AIEnabled,
			Dialect:               dto.AIDialect,
			ConfirmationMode:      dto.AIConfirmationMode,
			ChatScope:             dto.AIChatScope,
			AllowNewConnections:   dto.AIAllowNewConnections,
			MCPRootEnabled:        dto.AIMCPRootEnabled,
			BaseURL:               dto.AIBaseURL,
			Model:                 dto.AIModel,
			GuardModel:            dto.AIGuardModel,
			HistoryRetentionDays:  dto.AIHistoryRetentionDays,
			SystemPrompt:          dto.AISystemPrompt,
			AlwaysConfirmCommands: dto.AIAlwaysConfirmCommands,
		},
	}
}

// AIKeyHint turns the stored endpoint key into the only facts about it the settings dialog is
// allowed to show: whether one exists, and a tail that tells two of them apart.
//
// A key shorter than twelve characters gets no tail at all rather than its last four — for a key
// that short, "the last four" is the whole secret, and a hint that distinguishes nothing is
// cheaper than one that quotes a credential into a webview.
func AIKeyHint(key []byte) (set bool, hint string) {
	if len(key) == 0 {
		return false, ""
	}
	if len(key) < 12 {
		return true, "••••"
	}
	return true, "…" + string(key[len(key)-4:])
}
