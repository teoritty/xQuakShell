package main

import (
	"embed"
	"log/slog"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"xquakshell/internal/domain"
	"xquakshell/internal/infra/locale"
	"xquakshell/internal/infra/plugin/sandbox"
	"xquakshell/internal/infra/portable"
	"xquakshell/internal/presentation/detachwin"
	"xquakshell/internal/presentation/logwindow"
)

//go:embed all:frontend/dist
var assets embed.FS

// appIcon is the window/taskbar icon for Linux. Wails only sets the GTK window icon when the app
// passes it explicitly via linux.Options.Icon; it does not read build/appicon.png on its own.
// The source lives in images/ rather than build/ because the whole build/ tree is gitignored, so
// embedding from there would compile locally and fail in CI. Windows takes its icon from the
// resource compiled in via build/windows/icon.ico (see the preBuildHook in wails.json).
//
//go:embed images/icon.png
var appIcon []byte

// buildMarker is a conspicuous, impossible-to-miss startup log line used
// solely to confirm which binary is actually running while debugging the
// channel.open hang for xqs-plugin-vnc.
const buildMarker = "BUILD-MARKER-CHANNEL-OPEN-TRACE-20260718"

// viewerLocaleCatalog builds the language catalogue for the log viewer subprocess.
//
// The viewer is dispatched before composeApp on purpose - nothing it does needs the application -
// so it cannot take the catalogue composeApp builds, and this mints its own from the same packs.
// It is the only dependency the viewer has beyond its stream address.
//
// nil on failure, and the viewer draws in English: a broken language pack is not a reason to
// refuse to show logs, which are English anyway.
func viewerLocaleCatalog() domain.LocaleCatalog {
	catalog, err := locale.NewCatalog(portable.NewLayoutAdapter(portable.Default).DataRoot(), nil)
	if err != nil {
		return nil
	}
	return catalog
}

func main() {
	if logwindow.IsViewerMode(os.Args) {
		logwindow.RunViewerApp(os.Args, assets, viewerLocaleCatalog())
		return
	}
	// A detached window holds no session and never opens the vault - it asks the running
	// application over its pipe - so like the log viewer it starts before the data-root claim the
	// application it belongs to already holds (ADR-024).
	if detachwin.IsWindowMode(os.Args) {
		detachwin.RunWindowApp(detachedWindowConfig())
		return
	}
	// The sandbox shim is this binary confining itself and then becoming a plugin. It has to be
	// dispatched before composeApp for the same reason the log viewer is — nothing it does needs
	// the application, and building one would be a window, a vault handle and a plugin registry
	// created only to be discarded at the execve two lines later. RunShim never returns.
	if sandbox.IsShimMode(os.Args) {
		sandbox.RunShim(os.Args)
	}

	// The data root is claimed before composeApp, not inside it: composing opens the audit
	// database and prepares the portable directories, and a second instance must not touch any of
	// that while the first one is using it. The log viewer and the shim above never write the data
	// root, which is why they run without the claim. The release is deferred past wails.Run so the
	// claim outlives OnShutdown and with it the final vault flush.
	claim := defaultInstanceGuard().claim(portable.Default.DataRoot())
	if !claim.proceed {
		os.Exit(claim.exitCode)
	}
	defer claim.release()

	app := composeApp()
	if claim.degraded != nil {
		slog.Warn("starting without the single-instance lock; a second copy opened on this data "+
			"folder would not be stopped", "err", claim.degraded)
	}
	slog.Debug(buildMarker)

	windowsOpts := &windows.Options{
		WebviewIsTransparent:              true,
		WindowIsTranslucent:               false,
		DisableFramelessWindowDecorations: false,
		Theme:                             windows.Dark,
		WebviewBrowserPath:                findLocalWebView2Runtime(),
		Messages:                          webview2Messages(),
	}

	err := wails.Run(&options.App{
		Title:     "xQuakShell",
		Width:     1280,
		Height:    800,
		MinWidth:  900,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: app.pluginAssetHandler(),
		},
		BackgroundColour: &options.RGBA{R: 30, G: 30, B: 30, A: 255},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: windowsOpts,
		Linux: &linux.Options{
			Icon: appIcon,
		},
	})

	if err != nil {
		reportStartupFailure(err)
	}
}
