package detachwin

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"xquakshell/internal/pkg/safego"
)

// WindowConfig carries what a detached window shares with the main one.
type WindowConfig struct {
	// Dist is the built frontend (frontend/dist), with detached.html at its root.
	Dist fs.FS
	// Windows must name the same WebView2 runtime as the main window: two processes may share a
	// WebView2 profile only when they run the same runtime, and a portable build bundles its own.
	Windows *windows.Options
	Icon    []byte
}

// RunWindowApp runs one detached window until its tab returns, it is closed, or the main process
// goes away. It never returns before the window is gone.
func RunWindowApp(cfg WindowConfig) {
	// stdout is the pipe to the main process. Anything else printing to it - the Wails logger, a
	// stray fmt.Println in a dependency - would be read as a corrupt frame and tear the window
	// down, so the pipe is taken here and stdout pointed at nowhere for everyone else.
	pipeOut := os.Stdout
	if devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		os.Stdout = devnull
	}

	app := &DetachedWindowApp{}
	var appCtx context.Context
	quit := func() {
		app.allowClose.Store(true)
		if appCtx == nil {
			os.Exit(0)
		}
		wailsrt.Quit(appCtx)
	}
	app.link = newChildLink(pipeOut, func(name string, data json.RawMessage) {
		if appCtx != nil {
			wailsrt.EventsEmit(appCtx, name, data)
		}
	}, quit)

	err := wails.Run(&options.App{
		Title:     "xQuakShell",
		Width:     1000,
		Height:    680,
		MinWidth:  480,
		MinHeight: 320,
		AssetServer: &assetserver.Options{
			Assets:     cfg.Dist,
			Handler:    childAssetHandler(app.link),
			Middleware: assetserver.ChainMiddleware(detachedEntry),
		},
		BackgroundColour: &options.RGBA{R: 30, G: 30, B: 30, A: 255},
		Logger:           silentLogger{},
		OnStartup: func(ctx context.Context) {
			appCtx, app.ctx = ctx, ctx
			safego.GoNamed("detachwin.link", func() { app.link.run(os.Stdin) })
			safego.GoNamed("detachwin.place", func() { app.placeWindow(ctx) })
		},
		OnBeforeClose: app.beforeClose,
		Bind:          []interface{}{app},
		Windows:       cfg.Windows,
		Linux:         &linux.Options{Icon: cfg.Icon},
	})
	if err != nil {
		slog.Error("detached window failed", "err", err)
	}
}

// detachedEntry serves detached.html for the root, the way the log viewer serves logviewer.html.
func detachedEntry(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "" {
			r.URL.Path = "/detached.html"
		}
		next.ServeHTTP(w, r)
	})
}

// silentLogger keeps the Wails logger off stdout; see RunWindowApp.
type silentLogger struct{}

func (silentLogger) Print(string)   {}
func (silentLogger) Trace(string)   {}
func (silentLogger) Debug(string)   {}
func (silentLogger) Info(string)    {}
func (silentLogger) Warning(string) {}
func (silentLogger) Error(m string) { slog.Error("detached window: " + m) }
func (silentLogger) Fatal(m string) { slog.Error("detached window fatal: " + m) }
