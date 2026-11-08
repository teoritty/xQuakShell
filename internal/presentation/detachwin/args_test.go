package detachwin

import "testing"

func TestIsWindowMode(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"xqs.exe"}, false},
		{[]string{"xqs.exe", "--log-viewer"}, false},
		{[]string{"xqs.exe", FlagDetachedWindow}, true},
		{[]string{"xqs.exe", "--parent-pid=1", FlagDetachedWindow}, true},
		// args[0] is the program, never a flag: a binary renamed to the flag must not start as a window.
		{[]string{FlagDetachedWindow}, false},
	}
	for _, c := range cases {
		if got := IsWindowMode(c.args); got != c.want {
			t.Errorf("IsWindowMode(%q) = %v, want %v", c.args, got, c.want)
		}
	}
}

func TestLaunchArgsStartWindowMode(t *testing.T) {
	args := launchArgs()
	if !IsWindowMode(append([]string{"xqs.exe"}, args...)) {
		t.Fatalf("launchArgs() = %q does not start the child in window mode", args)
	}
	for _, a := range args {
		if len(a) > 64 {
			t.Errorf("launch argument %q is long; nothing but fixed flags belongs on a command line other processes can read", a)
		}
	}
}
