package wails

import (
	"encoding/json"

	"xquakshell/internal/presentation/detachwin"
)

// DetachRequestDTO is the main window handing one tab to a separate window (ADR-024).
//
// Snapshot is the tab's state as the frontend serialized it - terminal contents, the file pane's
// path - and stays opaque to Go: only the frontend that wrote it reads it back.
type DetachRequestDTO struct {
	TabID    string          `json:"tabId"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	Snapshot json.RawMessage `json:"snapshot"`
	X        int             `json:"x"`
	Y        int             `json:"y"`
	Width    int             `json:"width"`
	Height   int             `json:"height"`
}

func detachRequestFromDTO(d DetachRequestDTO) detachwin.DetachRequest {
	return detachwin.DetachRequest{
		TabID: d.TabID, Kind: d.Kind, Title: d.Title, Snapshot: d.Snapshot,
		X: d.X, Y: d.Y, Width: d.Width, Height: d.Height,
	}
}
