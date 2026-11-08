package detachwin

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
)

var (
	// ErrUnknownMethod is a call naming no exported method of the target.
	ErrUnknownMethod = errors.New("detachwin: unknown method")
	// ErrDeniedMethod is a call naming a method the main process keeps from children.
	ErrDeniedMethod = errors.New("detachwin: method not available in a detached window")
	// ErrBadArgs is a call whose arguments do not match the method's parameters.
	ErrBadArgs = errors.New("detachwin: bad arguments")
	// ErrMethodPanicked is a call whose handler panicked.
	ErrMethodPanicked = errors.New("detachwin: method failed")
)

var errorType = reflect.TypeFor[error]()

// Dispatcher runs a child's call on the same facade Wails binds for the main window.
//
// It works by reflection for the reason Wails does: the facade has well over a hundred bound
// methods, and a hand-written forwarding table would be a second copy of that surface that drifts
// the first time someone adds a binding and forgets the other. The shapes it accepts are the ones
// Wails accepts - JSON-decodable parameters, and no result, one result, an error, or both.
type Dispatcher struct {
	target  reflect.Value
	methods map[string]reflect.Method
	deny    map[string]bool
}

// NewDispatcher indexes target's exported methods once. Names in deny are refused even though the
// target has them.
func NewDispatcher(target any, deny []string) *Dispatcher {
	v := reflect.ValueOf(target)
	t := v.Type()
	d := &Dispatcher{target: v, methods: make(map[string]reflect.Method, t.NumMethod()), deny: make(map[string]bool, len(deny))}
	for i := range t.NumMethod() {
		m := t.Method(i)
		d.methods[m.Name] = m
	}
	for _, name := range deny {
		d.deny[name] = true
	}
	return d
}

// Call decodes args into method's parameters, runs it, and encodes its non-error result.
func (d *Dispatcher) Call(method string, args []json.RawMessage) (result json.RawMessage, err error) {
	if d.deny[method] {
		return nil, fmt.Errorf("%w: %s", ErrDeniedMethod, method)
	}
	m, ok := d.methods[method]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownMethod, method)
	}
	in, err := decodeArgs(m.Type, args)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrBadArgs, method, err)
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("detached window call panicked", "method", method, "panic", r)
			result, err = nil, fmt.Errorf("%w: %s", ErrMethodPanicked, method)
		}
	}()
	return encodeResults(d.target.Method(m.Index).Call(in))
}

// decodeArgs skips parameter 0 of the method type, which is the receiver.
func decodeArgs(mt reflect.Type, args []json.RawMessage) ([]reflect.Value, error) {
	want := mt.NumIn() - 1
	if len(args) != want {
		return nil, fmt.Errorf("got %d arguments, want %d", len(args), want)
	}
	in := make([]reflect.Value, want)
	for i := range want {
		p := reflect.New(mt.In(i + 1))
		if err := json.Unmarshal(args[i], p.Interface()); err != nil {
			return nil, fmt.Errorf("argument %d: %w", i+1, err)
		}
		in[i] = p.Elem()
	}
	return in, nil
}

func encodeResults(out []reflect.Value) (json.RawMessage, error) {
	var value any
	for _, o := range out {
		if o.Type().Implements(errorType) && o.Type().Kind() == reflect.Interface {
			if !o.IsNil() {
				return nil, o.Interface().(error)
			}
			continue
		}
		value = o.Interface()
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode result: %w", err)
	}
	return b, nil
}
