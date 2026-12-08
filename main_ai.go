package main

import (
	"fmt"
	"os"

	"xquakshell/internal/domain"
	infrai "xquakshell/internal/infra/ai"
	presentation "xquakshell/internal/presentation/wails"
	"xquakshell/internal/usecase"
)

// composeAI wires the AI feature: the operations broker, the agent loop, the confirmation prompts
// and the adapters for the ports the broker declares but cannot implement itself.
//
// It runs after the presentation object exists because the broker is built over services that are
// constructed inside it - the session manager, the transfers, the settings, the audit log - and
// handing those to NewAppAPI would mean building them outside the graph that needs them.
//
// The adapters are the security-relevant part of this file. KnownHosts is an optional port, and a
// broker without one refuses an AI-originated connect outright because failing open there would be
// auto-trust reached through a missing wire rather than through a setting; the adapter is what
// makes the refusal correct instead of merely safe, by answering for the hosts the user has
// already verified in a normal session.
func composeAI(api *presentation.AppAPI, knownHosts domain.KnownHostsRepository, auditLog domain.AuditLogRepository, vaultDir string) {
	confirm := &usecase.AIConfirmPrompts{}
	broker := usecase.NewAIBroker(usecase.AIBrokerConfig{
		Settings:  api.SettingsService(),
		Sessions:  api.Sessions(),
		Audit:     api.Audit(),
		Transfers: api.Transfers(),
		Confirm:   confirm,
		ConfirmUI: api.AIConfirmUI(),
		KnownHosts: aiKnownHosts{
			repo: knownHosts,
		},
		Connections: api.Vault(),
		Staging:     aiStagingDirs{},
		// The staging tree sits with the vault rather than with the user's project: it is
		// application-owned state an agent produced, and vaultDir - the caller passes
		// paths.VaultDir() - is the directory this installation is allowed to call its own.
		DataDir: vaultDir,
	})
	api.SetAIServices(
		usecase.NewAIChatService(usecase.AIChatServiceConfig{
			Broker:   broker,
			Settings: api.SettingsService(),
			// The dialect decides which adapter dials, and the endpoint key is assembled from the
			// vault per turn by the settings service. Neither crosses the bridge in either
			// direction: the chat panel sees events, never the configuration that produced them.
			NewClient: infrai.New,
			Emit:      api.EmitAIChat,
		}),
		confirm,
		usecase.NewAIAuditRecorder(auditLog),
	)

	// The MCP door shares the broker above rather than getting its own: the whole point of one
	// broker for both doors is that scope, confirmation policy, path roots and audit are decided
	// identically no matter which door the request entered through.
	bridge := newAIBridge(api.SettingsService(), vaultDir)
	bridge.door = usecase.NewAIMCP(usecase.AIMCPConfig{
		Broker:   broker,
		Settings: api.SettingsService(),
		Token:    bridge.currentToken,
		// The bridge binary and the application are released together (same tag, stamped into
		// both at build time). Naming this version here is what lets a stale xqmcpbridge next
		// to a fresh application fail at the pairing with a sentence instead of half-running.
		AppVersion: presentation.AppVersion,
	})
	api.SetAIBridge(bridge)
	// A no-op while the vault is locked - the settings cannot be read, and a pairing that cannot
	// be confirmed is not started. The SaveAISettings path is what actually turns it on.
	api.SyncAIBridge()
}

// aiKnownHosts answers the broker's one question - has this host's key been verified before - out
// of the vault's known_hosts list.
//
// The comparison is domain.KnownHostMatches and not a string equality, because OpenSSH writes
// hashed host fields when HashKnownHosts is on and a hashed field can never textually equal the
// host it designates. An equality check would report every host in such a file as unknown and
// refuse the connect of a machine the user has already trusted, which reads to the user as the
// application losing knowledge they never removed.
type aiKnownHosts struct {
	repo domain.KnownHostsRepository
}

func (k aiKnownHosts) HasKnownHost(hostPort string) (bool, error) {
	entries, err := k.repo.List()
	if err != nil {
		return false, fmt.Errorf("read the known host list: %w", err)
	}
	for _, entry := range entries {
		if domain.KnownHostMatches(entry.Host, hostPort) {
			return true, nil
		}
	}
	return false, nil
}

// aiStagingDirs creates the directory one session's downloads land in.
//
// The mode is this adapter's promise, not the broker's: internal/usecase may not create anything
// on disk (ADR-007), and the host-filesystem port the file manager uses creates directories at
// 0755 because that is the mode a person browsing their own disk expects. A staging directory
// holds what an agent pulled off a remote machine into this user's profile without anybody naming
// the file, so it stays readable by its owner alone.
type aiStagingDirs struct{}

func (aiStagingDirs) CreateStagingDir(dirPath string) error {
	return os.MkdirAll(dirPath, 0o700)
}
