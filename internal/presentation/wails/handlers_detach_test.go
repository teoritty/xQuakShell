package wails

import (
	"errors"
	"strings"
	"testing"

	"xquakshell/internal/presentation/detachwin"
)

type fakeDetach struct {
	prepared   []string
	detached   []detachwin.DetachRequest
	acked      []string
	cancelled  []string
	returnAll  int
	stopped    int
	prepareErr error
	detachErr  error
}

func (f *fakeDetach) Prepare(tabID string) error {
	f.prepared = append(f.prepared, tabID)
	return f.prepareErr
}
func (f *fakeDetach) Detach(req detachwin.DetachRequest) error {
	f.detached = append(f.detached, req)
	return f.detachErr
}
func (f *fakeDetach) Cancel(tabID string)      { f.cancelled = append(f.cancelled, tabID) }
func (f *fakeDetach) AckReturned(tabID string) { f.acked = append(f.acked, tabID) }
func (f *fakeDetach) ReturnAll()               { f.returnAll++ }
func (f *fakeDetach) Stop()                    { f.stopped++ }

func detachAPI(unlocked bool) (*AppAPI, *fakeDetach) {
	d := &fakeDetach{}
	a := &AppAPI{vaultRepo: &stubVaultRepo{unlocked: unlocked}}
	a.SetDetachCommands(d)
	return a, d
}

func TestDetachTabForwardsToTheHub(t *testing.T) {
	a, d := detachAPI(true)
	if err := a.PrepareDetachTab("s1"); err != nil {
		t.Fatal(err)
	}
	req := DetachRequestDTO{TabID: "s1", Kind: "session", Title: "web", Snapshot: []byte(`{"terminal":"x"}`), X: 5, Y: 6, Width: 800, Height: 600}
	if err := a.DetachTab(req); err != nil {
		t.Fatal(err)
	}
	a.AckDetachedTabReturned("s1")
	if len(d.prepared) != 1 || len(d.detached) != 1 || len(d.acked) != 1 {
		t.Fatalf("hub saw prepare=%v detach=%v ack=%v", d.prepared, d.detached, d.acked)
	}
	got := d.detached[0]
	if got.TabID != "s1" || got.Kind != "session" || got.Title != "web" || string(got.Snapshot) != `{"terminal":"x"}` ||
		got.X != 5 || got.Y != 6 || got.Width != 800 || got.Height != 600 {
		t.Errorf("hub got %+v; every field of the request must reach it", got)
	}
}

func TestDetachTabRefusesBadInput(t *testing.T) {
	a, d := detachAPI(true)
	if err := a.PrepareDetachTab(""); !errors.Is(err, errDetachBadTab) {
		t.Errorf("Prepare(\"\") = %v, want errDetachBadTab", err)
	}
	if err := a.DetachTab(DetachRequestDTO{TabID: "s1", Kind: "printer"}); !errors.Is(err, errDetachBadTab) {
		t.Errorf("Detach of an unknown kind = %v, want errDetachBadTab", err)
	}
	if len(d.prepared)+len(d.detached) != 0 {
		t.Error("an invalid request reached the hub")
	}
}

func TestDetachTabRefusesWhileLocked(t *testing.T) {
	a, d := detachAPI(false)
	if err := a.PrepareDetachTab("s1"); !errors.Is(err, errDetachLocked) {
		t.Errorf("Prepare with a locked vault = %v, want errDetachLocked", err)
	}
	if err := a.DetachTab(DetachRequestDTO{TabID: "s1", Kind: "session"}); !errors.Is(err, errDetachLocked) {
		t.Errorf("Detach with a locked vault = %v, want errDetachLocked", err)
	}
	if len(d.prepared)+len(d.detached) != 0 {
		t.Error("a locked vault let a tab out of the main window")
	}
}

func TestDetachTabWithoutHubFailsCleanly(t *testing.T) {
	a := &AppAPI{vaultRepo: &stubVaultRepo{unlocked: true}}
	if err := a.PrepareDetachTab("s1"); !errors.Is(err, errDetachUnavailable) {
		t.Errorf("Prepare without a hub = %v, want errDetachUnavailable", err)
	}
	a.AckDetachedTabReturned("s1") // must not panic
	a.returnDetachedTabs()
}

func TestDetachDropPointClassifiesThePointer(t *testing.T) {
	main := detachwin.Rect{Left: 0, Top: 0, Right: 1000, Bottom: 800}
	cases := []struct {
		x, y    int
		known   bool
		outside bool
		why     string
	}{
		{1500, 300, true, true, "a pointer beside the main window detaches the dragged tab there"},
		{500, 300, true, false, "a drop inside the main window is an ordinary tile move"},
		{0, 0, false, false, "with no pointer position nothing may be detached on a guess"},
	}
	for _, c := range cases {
		got := dropPointFrom(c.x, c.y, c.known, main, true)
		if got.Outside != c.outside {
			t.Errorf("dropPointFrom(%d,%d,known=%v).Outside = %v, want %v; %s", c.x, c.y, c.known, got.Outside, c.outside, c.why)
		}
	}
	if got := dropPointFrom(1500, 300, true, detachwin.Rect{}, false); got.Outside {
		t.Error("an unknown main window rect (minimized, Linux) must never count as 'outside'")
	}
}

func TestCancelDetachTabReachesTheHub(t *testing.T) {
	a, d := detachAPI(true)
	a.CancelDetachTab("s1")
	if len(d.cancelled) != 1 || d.cancelled[0] != "s1" {
		t.Errorf("hub saw cancels %v; a failed detach must release the held output", d.cancelled)
	}
	(&AppAPI{}).CancelDetachTab("s1") // without a hub: no panic
}

func TestDetachErrorsAreUserSafe(t *testing.T) {
	a, d := detachAPI(true)
	d.prepareErr = detachwin.ErrAlreadyDetached
	err := a.PrepareDetachTab("s1")
	if !errors.Is(err, errDetachAlready) {
		t.Errorf("Prepare of a detached tab = %v, want errDetachAlready", err)
	}
	d.prepareErr, d.detachErr = nil, errors.New("start detached window: exec: file not found")
	err = a.DetachTab(DetachRequestDTO{TabID: "s2", Kind: "session"})
	if !errors.Is(err, errDetachFailed) || strings.Contains(err.Error(), "exec") {
		t.Errorf("Detach error = %q; launch internals must not reach the UI (§5.2)", err)
	}
}

func TestLockReturnsDetachedTabsFirst(t *testing.T) {
	a, d := detachAPI(true)
	a.returnDetachedTabs()
	if d.returnAll != 1 {
		t.Errorf("ReturnAll called %d times, want 1; the lock must bring every tab home before it closes sessions", d.returnAll)
	}
}
