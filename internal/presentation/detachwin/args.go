package detachwin

// FlagDetachedWindow starts this binary as one detached window instead of the application.
const FlagDetachedWindow = "--detached-window"

// IsWindowMode reports whether args start a detached window. args[0] is the program.
func IsWindowMode(args []string) bool {
	if len(args) < 2 {
		return false
	}
	for _, a := range args[1:] {
		if a == FlagDetachedWindow {
			return true
		}
	}
	return false
}

// launchArgs is the whole command line a window is started with. Everything it needs - which tab,
// its state, where to open - arrives over the pipe instead: a command line is readable by other
// processes, and a terminal snapshot is exactly what must not be.
func launchArgs() []string {
	return []string{FlagDetachedWindow}
}
