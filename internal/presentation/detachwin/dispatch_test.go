package detachwin

import (
	"encoding/json"
	"errors"
	"testing"
)

type fakeTarget struct {
	lastName string
	lastPort int
}

type fakeConn struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

var errFakeNotFound = errors.New("connection not found")

func (f *fakeTarget) GetFolders() []string { return []string{"a", "b"} }
func (f *fakeTarget) Rename(name string, port int) error {
	f.lastName, f.lastPort = name, port
	return nil
}
func (f *fakeTarget) Echo(c fakeConn) (fakeConn, error) { return c, nil }
func (f *fakeTarget) Fail(id string) (fakeConn, error)  { return fakeConn{}, errFakeNotFound }
func (f *fakeTarget) Startup()                          {}
func (f *fakeTarget) Ping()                             {}
func (f *fakeTarget) Boom()                             { panic("handler bug") }

func TestDispatcherRecoversFromPanic(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, nil)
	if _, err := d.Call("Boom", nil); !errors.Is(err, ErrMethodPanicked) {
		t.Errorf("err = %v, want ErrMethodPanicked; a handler bug must fail one call, not the hub", err)
	}
}

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDispatcherCallsMethodAndEncodesResult(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, nil)
	got, err := d.Call("GetFolders", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `["a","b"]` {
		t.Errorf("result = %s, want [\"a\",\"b\"]", got)
	}
}

func TestDispatcherDecodesScalarArgs(t *testing.T) {
	ft := &fakeTarget{}
	d := NewDispatcher(ft, nil)
	got, err := d.Call("Rename", []json.RawMessage{raw(t, "srv"), raw(t, 2222)})
	if err != nil {
		t.Fatal(err)
	}
	if ft.lastName != "srv" || ft.lastPort != 2222 {
		t.Errorf("method saw (%q, %d), want (srv, 2222)", ft.lastName, ft.lastPort)
	}
	if string(got) != "null" {
		t.Errorf("result of an error-only method = %s, want null", got)
	}
}

func TestDispatcherDecodesStructArgs(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, nil)
	got, err := d.Call("Echo", []json.RawMessage{raw(t, fakeConn{Host: "h", Port: 22})})
	if err != nil {
		t.Fatal(err)
	}
	var c fakeConn
	if err := json.Unmarshal(got, &c); err != nil || c.Host != "h" || c.Port != 22 {
		t.Errorf("Echo round trip = %s (%v), want {h 22}", got, err)
	}
}

func TestDispatcherReturnsMethodError(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, nil)
	got, err := d.Call("Fail", []json.RawMessage{raw(t, "x")})
	if !errors.Is(err, errFakeNotFound) {
		t.Fatalf("err = %v, want the method's own error so the child shows the same message", err)
	}
	if got != nil {
		t.Errorf("result alongside an error = %s, want nil", got)
	}
}

func TestDispatcherRefusesUnknownMethod(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, nil)
	if _, err := d.Call("DeleteEverything", nil); !errors.Is(err, ErrUnknownMethod) {
		t.Errorf("err = %v, want ErrUnknownMethod", err)
	}
}

func TestDispatcherRefusesDeniedMethod(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, []string{"Startup"})
	if _, err := d.Call("Startup", nil); !errors.Is(err, ErrDeniedMethod) {
		t.Errorf("err = %v, want ErrDeniedMethod; lifecycle hooks must not be reachable from a child", err)
	}
	if _, err := d.Call("Ping", nil); err != nil {
		t.Errorf("Ping: %v; the deny-list must not catch methods it does not name", err)
	}
}

func TestDispatcherRefusesBadArgs(t *testing.T) {
	d := NewDispatcher(&fakeTarget{}, nil)
	cases := map[string][]json.RawMessage{
		"too few":    {raw(t, "srv")},
		"too many":   {raw(t, "srv"), raw(t, 1), raw(t, 2)},
		"wrong type": {raw(t, "srv"), raw(t, "not a number")},
	}
	for name, args := range cases {
		if _, err := d.Call("Rename", args); !errors.Is(err, ErrBadArgs) {
			t.Errorf("%s: err = %v, want ErrBadArgs", name, err)
		}
	}
}
