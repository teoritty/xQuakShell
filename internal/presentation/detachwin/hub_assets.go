package detachwin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// AssetMethod is the call a detached window makes for a URL its own asset server cannot answer:
// plugin icons, plugin UI and - where the embed tunnel is served through the asset server rather
// than a loopback listener - the embedded viewer. Those handlers live in the main process with the
// plugin registry, so the window asks for them here. It is not an AppAPI method name, so the
// dispatcher can never be reached through it.
const AssetMethod = "@asset"

// AssetReply carries a response across the pipe; only what a webview needs to render it survives.
type AssetReply struct {
	Status      int    `json:"status"`
	ContentType string `json:"contentType,omitempty"`
	Body        []byte `json:"body,omitempty"`
}

func (h *Hub) serveAsset(args []json.RawMessage) (json.RawMessage, error) {
	if h.opts.Assets == nil || len(args) != 1 {
		return json.Marshal(AssetReply{Status: http.StatusNotFound})
	}
	var target string
	if err := json.Unmarshal(args[0], &target); err != nil {
		return nil, fmt.Errorf("%w: asset path: %w", ErrBadArgs, err)
	}
	u, err := url.ParseRequestURI(target)
	if err != nil {
		return nil, fmt.Errorf("%w: asset path: %w", ErrBadArgs, err)
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("asset request: %w", err)
	}
	rec := &assetRecorder{header: http.Header{}, status: http.StatusOK}
	h.opts.Assets.ServeHTTP(rec, req)
	return json.Marshal(AssetReply{Status: rec.status, ContentType: rec.header.Get("Content-Type"), Body: rec.body.Bytes()})
}

// assetRecorder is the minimal ResponseWriter the asset handlers need; httptest is for tests.
type assetRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	wrote  bool
}

func (r *assetRecorder) Header() http.Header { return r.header }

func (r *assetRecorder) WriteHeader(status int) {
	if !r.wrote {
		r.status, r.wrote = status, true
	}
}

func (r *assetRecorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.body.Write(b)
}
