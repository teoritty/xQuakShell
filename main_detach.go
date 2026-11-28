package main

import (
	"io/fs"
	"log/slog"

	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"xquakshell/internal/presentation/detachwin"
	presentation "xquakshell/internal/presentation/wails"
)

// detachDenied are the bound methods a detached window may not call through the hub. A window
// opening or returning other windows would be a second hub with no owner; the rest of the facade
// is the same surface the main window has, since the window runs the same frontend (ADR-024).
var detachDenied = []string{"PrepareDetachTab", "DetachTab", "CancelDetachTab", "AckDetachedTabReturned", "DetachDropPoint"}

// detachOrdered are run one at a time per window: a window's keystrokes and resizes must reach the
// session in the order they were made.
var detachOrdered = []string{
	"SendTerminalInput", "TerminalResize",
	"SendLocalTerminalInput", "ResizeLocalTerminal",
	"SendSurfaceInput", "ResizeSurface",
}

// wireDetachedWindows gives the application its detached-window hub.
func wireDetachedWindows(app *App) {
	hub := detachwin.NewHub(detachwin.HubOptions{
		Launcher:   detachwin.ExecLauncher{},
		Dispatcher: detachwin.NewDispatcher(app, detachDenied),
		ToMain:     app.api.EmitToMainWindow,
		// Per-tab output, and the JSON key naming its tab. Everything else is broadcast: the main
		// window needs a detached session's state changes too, to keep its tree right.
		Routes: map[string]string{
			presentation.EventTerminalOutput:      "sessionId",
			presentation.EventPluginSurfaceOutput: "surfaceId",
			presentation.EventLocalTerminalOutput: "id",
		},
		Assets:         app.pluginAssetHandler(),
		MainWindowRect: detachwin.MainWindowRect,
		OrderedMethods: detachOrdered,
	})
	app.api.SetEventSink(hub.Sink)
	app.api.SetDetachCommands(hub)
}

// detachedWindowConfig is what a detached window process shares with the main window.
func detachedWindowConfig() detachwin.WindowConfig {
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		slog.Error("detached window assets unavailable", "err", err)
	}
	return detachwin.WindowConfig{
		Dist: dist,
		Windows: &windows.Options{
			WebviewIsTransparent: true,
			Theme:                windows.Dark,
			WebviewBrowserPath:   findLocalWebView2Runtime(),
			Messages:             webview2Messages(),
		},
		Icon: appIcon,
	}
}
