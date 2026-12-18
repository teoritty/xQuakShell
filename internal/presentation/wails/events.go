package wails

// Event name constants emitted from Go to the frontend.
const (
	EventSessionStateChanged        = "SessionStateChanged"
	EventSessionClosed              = "SessionClosed"
	EventTerminalOutput             = "TerminalOutput"
	EventRemoteTreeUpdated          = "RemoteTreeUpdated"
	EventTransferProgress           = "TransferProgress"
	EventVaultLocked                = "VaultLocked"
	EventFoldersUpdated             = "FoldersUpdated"
	EventConnectionsUpdated         = "ConnectionsUpdated"
	EventHostKeyRequired            = "HostKeyRequired"
	EventPeerTrustRequired          = "PeerTrustRequired"
	EventPassphraseRequired         = "PassphraseRequired"
	EventPassphrasePromptClosed     = "PassphrasePromptClosed"
	EventAgentConfirmRequired       = "AgentConfirmRequired"
	EventAgentConfirmClosed         = "AgentConfirmClosed"
	EventSFTPReady                  = "SFTPReady"
	EventTerminalReady              = "TerminalReady"
	EventPingUpdated                = "PingUpdated"
	EventPingCycleUpdated           = "PingCycleUpdated"
	EventTransferCompleted          = "TransferCompleted"
	EventFileEdited                 = "FileEdited"
	EventPluginContributionsChanged = "PluginContributionsChanged"
	EventPluginViewMessage          = "PluginViewMessage"
	EventPluginStateChanged         = "PluginStateChanged"
	EventSessionEmbedReady          = "SessionEmbedReady"
	EventDebugLogWindowChanged      = "DebugLogWindowChanged"
	EventUpdateAvailable            = "UpdateAvailable"
	EventDiscoveryTreeChanged       = "DiscoveryTreeChanged"
	EventPluginSurfaceOpened        = "PluginSurfaceOpened"
	EventPluginSurfaceOutput        = "PluginSurfaceOutput"
	EventPluginSurfaceChanged       = "PluginSurfaceChanged"
	EventPluginSurfaceClosed        = "PluginSurfaceClosed"
	EventLocalTerminalOutput        = "LocalTerminalOutput"
	EventLocalTerminalClosed        = "LocalTerminalClosed"
	EventPluginDialogOpened         = "PluginDialogOpened"
	EventPluginDialogClosed         = "PluginDialogClosed"
	EventPluginDialogError          = "PluginDialogError"
	EventPluginNodeDetails          = "PluginNodeDetails"
	// EventAIChat streams one step of an agent loop to the chat panel. Several chat doors can be
	// open at once and the payload names which one, so the panel filters on the chat id rather
	// than on there being only one sender.
	EventAIChat = "ai:chat"
	// The confirmation pair mirrors the forwarded-agent one: a required event opens the dialog
	// and carries everything needed to answer it, a closed event withdraws it. The closed event
	// always follows, including when the wait ended on its own deadline - a dialog that outlives
	// the call it belongs to can still be approved by whoever finds it, which is the outcome the
	// timeout exists to prevent.
	EventAIConfirmRequired = "AIConfirmRequired"
	EventAIConfirmClosed   = "AIConfirmClosed"
	// EventSFTPUnavailable tells the file panel why its browser never became ready: the
	// server rejected the sftp subsystem outright, or accepted the request and never
	// started it. Either way only the file panel is affected - the terminal streams
	// regardless - so the panel says so instead of waiting for an SFTPReady that will
	// never arrive.
	EventSFTPUnavailable = "SFTPUnavailable"
)

// DiscoveryTreeChangedPayload names the connection and the node whose branch changed (ADR-014).
// There is no sessionId here or anywhere else the frontend can see: sessions are how the host
// reaches a plugin, connections are how the user sees the tree.
type DiscoveryTreeChangedPayload struct {
	ConnectionID string `json:"connectionId"`
	// NodeID is the node whose children changed; "" means the connection root, i.e. the whole
	// subtree. It is present because updates are coalesced per node, not per connection.
	NodeID string `json:"nodeId"`
}

// TerminalOutputPayload carries terminal output data for a specific session.
type TerminalOutputPayload struct {
	SessionID string `json:"sessionId"`
	Output    string `json:"output"`
}

// TransferProgressPayload carries progress for a long-running operation.
// TECH DEBT: named "Transfer" for pragmatic reuse of the existing event/store/
// panel; it now also carries delete/chmod/chown operations (see Kind). A future
// refactor should rename this vocabulary to a generic "Operation".
type TransferProgressPayload struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	Kind      string `json:"kind"`
	LocalPath string `json:"localPath"`
	// RemotePath is a display caption ("3 items" for a batch) — the frontend
	// must never parse it as a path. RefreshDir is the machine-readable
	// directory to reload and is always populated; see usecase.TransferProgress.
	RemotePath string `json:"remotePath"`
	RefreshDir string `json:"refreshDir"`
	Done       int64  `json:"done"`
	Total      int64  `json:"total"`
	State      string `json:"state"`
}
