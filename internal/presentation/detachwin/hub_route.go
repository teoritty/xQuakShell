package detachwin

import (
	"encoding/json"
	"fmt"
)

// queued is one event held back for a window that cannot take it yet. It keeps both forms: the
// original value is what the main window's emitter is given, the JSON is what crosses the pipe.
type queued struct {
	name string
	data any
	raw  json.RawMessage
	// routed marks per-tab output, the only kind a crashed window's replay may carry: a broadcast
	// already reached the main window when it was emitted.
	routed bool
}

func (q queued) frame() Frame { return Frame{Kind: KindEvent, Event: q.name, Data: q.raw} }

// routeOf names the tab an event belongs to, or "" for an event every window should see.
//
// routes maps a per-tab event (terminal output and its kin) to the JSON key carrying the tab id.
// The keys come from the composition root rather than from constants here, so this package knows
// nothing about which presenter emits what.
func routeOf(routes map[string]string, name string, raw json.RawMessage) string {
	key, ok := routes[name]
	if !ok {
		return ""
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return ""
	}
	var id string
	if err := json.Unmarshal(fields[key], &id); err != nil {
		return ""
	}
	return id
}

func encodeEvent(name string, data any) (queued, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return queued{}, fmt.Errorf("encode event %s: %w", name, err)
	}
	return queued{name: name, data: data, raw: raw}, nil
}
