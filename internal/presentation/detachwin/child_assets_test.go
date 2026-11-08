package detachwin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChildAssetHandlerAsksTheMainProcess(t *testing.T) {
	h := newLinkHarness(t)
	handler := childAssetHandler(h.link)

	served := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/plugin-assets/p/ui.html?x=1", nil))
		served <- rec
	}()

	f := h.parent.read()
	var path string
	if f.Method != AssetMethod || len(f.Args) != 1 || json.Unmarshal(f.Args[0], &path) != nil || path != "/plugin-assets/p/ui.html?x=1" {
		t.Fatalf("parent got %+v, want an asset call for the request URI with its query", f)
	}
	reply, _ := json.Marshal(AssetReply{Status: 200, ContentType: "text/html", Body: []byte("<p>hi</p>")})
	h.parent.send(Frame{Kind: KindResult, ID: f.ID, Result: reply})

	rec := <-served
	if rec.Code != 200 || rec.Body.String() != "<p>hi</p>" || rec.Header().Get("Content-Type") != "text/html" {
		t.Errorf("served %d %q %q; the window must render what the main process served", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestChildAssetHandlerRefusesWrites(t *testing.T) {
	h := newLinkHarness(t)
	rec := httptest.NewRecorder()
	childAssetHandler(h.link).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/plugin-assets/p/x", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST answered %d, want 405; assets are read-only and the main asset server never takes writes", rec.Code)
	}
}
