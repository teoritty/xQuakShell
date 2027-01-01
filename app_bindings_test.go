package main

import (
	"reflect"
	"sort"
	"testing"

	presentation "xquakshell/internal/presentation/wails"
)

// App is a hand-written facade that Wails binds; every AppAPI handler must have
// a delegate on it or the method silently disappears from the generated JS
// bindings and only fails at runtime in the browser. This test catches a
// forgotten delegate at build time instead.
//
// Handlers deliberately not exposed to the frontend go in notBound with a reason.
var notBound = map[string]string{
	// Composition-root wiring, called from main_*.go at startup.
	"SetContext":                     "wiring",
	"SetEmbedBridge":                 "wiring",
	"SetForwardRuleValidator":        "wiring",
	"SetGitHubServices":              "wiring",
	"SetLocaleBroadcaster":           "wiring",
	"SetLocaleCatalog":               "wiring",
	"SetPluginCatalog":               "wiring",
	"SetUpdateService":               "wiring",
	"SetPluginArbitraryNetworkGrant": "wiring",
	"SetPluginAuthGrant":             "wiring",
	"SetPluginManager":               "wiring",
	"SetPluginMultiSessionGrant":     "wiring",
	"SetPluginTunnelGrant":           "wiring",
	"SetPluginVaultGrant":            "wiring",
	"SetPluginViewRelay":             "wiring",
	"SetDiscoveryService":            "wiring",
	"SetSurfaceService":              "wiring",
	"SetLocalTerminalService":        "wiring",
	"SetLocalShellCatalog":           "wiring",
	"SetDialogService":               "wiring",
	"SetNodeDetailsService":          "wiring",
	"SetPeerTrustService":            "wiring",
	"Sessions":                       "wiring: accessor for the composition root",
	"SettingsService":                "wiring: accessor for the composition root",
	"Transfers":                      "wiring: accessor for the composition root",
	"Vault":                          "wiring: accessor for the composition root",
	"Audit":                          "wiring: accessor for the composition root",
	"SetAIServices":                  "wiring, main_ai.go",
	"SetAIBridge":                    "wiring, main_ai.go",
	"SyncAIBridge":                   "harness listener re-sync on vault unlock/lock and after an AI settings save, never from JS",
	"AIConfirmUI":                    "wiring: the broker's confirmation emitter, handed over in main_ai.go",

	// Backend-initiated callbacks and lifecycle, never called from JS.
	"EmitPluginContributionsChanged": "backend-initiated event emitter",
	"EmitPluginStateChanged":         "backend-initiated event emitter",
	"EmitSyncStatus":                 "backend-initiated event emitter",
	"SetSyncServices":                "wiring",
	"SetTeamServices":                "wiring",
	"SetPluginSyncServices":          "wiring",
	"EmitPluginDataReport":           "backend-initiated event emitter",
	"EmitDiscoveryTreeChanged":       "backend-initiated event emitter",
	"EmitNodeDetailsChanged":         "backend-initiated event emitter",
	"EmitAIChat":                     "backend-initiated event emitter, handed to the chat loop in main_ai.go",
	"HandlePluginViewMessage":        "implements usecase.PluginViewSink",
	"OnEmbedReady":                   "callback for embedTunnels.SetEmbedReadyHandler",
	"StopDebugLogWindow":             "lifecycle, driven from the backend",
	"SyncDebugLogWindow":             "lifecycle, driven from the backend",
	"Shutdown":                       "lifecycle, driven by Wails on App",
	"SetEventSink":                   "wiring, main_detach.go",
	"SetDetachCommands":              "wiring, main_detach.go",
	"EmitToMainWindow":               "the detached-window hub's way to the main window, not a frontend call",
}

func exportedMethods(v any) []string {
	t := reflect.TypeOf(v)
	names := make([]string, 0, t.NumMethod())
	for i := 0; i < t.NumMethod(); i++ {
		names = append(names, t.Method(i).Name)
	}
	sort.Strings(names)
	return names
}

func TestAppExposesEveryAppAPIHandler(t *testing.T) {
	bound := make(map[string]bool)
	for _, n := range exportedMethods(&App{}) {
		bound[n] = true
	}

	for _, name := range exportedMethods(&presentation.AppAPI{}) {
		if reason, ok := notBound[name]; ok {
			t.Logf("AppAPI.%s intentionally not bound: %s", name, reason)
			continue
		}
		if !bound[name] {
			t.Errorf("AppAPI.%s has no delegate on App: it will be missing from the "+
				"Wails bindings and fail at runtime. Add a delegate in app.go, or "+
				"list it in notBound with a reason.", name)
		}
	}
}
