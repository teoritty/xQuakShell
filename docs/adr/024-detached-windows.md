# ADR-024: Detached Session Windows

## Status

Accepted

## Context

Every tab — an SSH session with its file pane, a Telnet terminal, a VNC or RDP desktop, the local
terminal, a plugin's log or console surface — lives in the tile grid of the one main window. Users
with two monitors want a tab on the other screen, and want it back in the grid afterwards without
reconnecting or losing what the terminal showed.

Three facts shape what is possible.

- **Wails v2 runs one window per process.** There is no API for a second window in the same
  process; the debug log viewer (`internal/presentation/logwindow`) is already a second process of
  the same binary for exactly this reason.
- **Everything that holds a secret lives in the main process**: the unlocked vault, the SSH
  connections built from it, the passphrase cache, the plugin hosts and their embed tunnels. None of
  that can move to another process without moving the secrets with it.
- **A terminal's scrollback lives in the main window's xterm instance**, not in the backend.
  Moving a tab with its state means moving that buffer.

## Decision

**1. A detached window is a child process of the same binary, started with `--detached-window`.**
It is a second Wails application that renders exactly one tab with the existing views
(`SessionView`, `SurfaceView`, `LocalTerminalView`), so every protocol — including plugin protocols
that do not exist yet — works without per-protocol code.

**2. Sessions never leave the main process.** The child owns no connection and never unlocks the
vault. It forwards every backend call to the main process through one generic binding,
`Call(method, args)`, which the main process dispatches onto the same `AppAPI` facade the main window
uses. Events the main process emits are fanned out to the children; per-tab output goes only to the
window that owns the tab.

**3. The transport is the child's inherited stdin/stdout, and nothing else.** No TCP or UNIX
listener is opened and no credential travels on the command line. A local process that is not the
child has no endpoint to connect to, so the question "who else can type into this SSH session"
has the same answer it had before this feature: nobody.

**4. The child is not more trusted than the main window, and not less.** It runs the same
frontend bundle from the same binary as the same user, so it gets the same call surface — with a
deny-list for lifecycle hooks (`Startup`, `DomReady`, `Shutdown`, `BeforeClose`) and for the
window-management calls themselves, so a child cannot spawn further windows. Frames are capped at
16 MiB; an oversized or malformed frame closes the window and returns its tab.

**5. A tab moves with a snapshot**: the serialized terminal (`@xterm/addon-serialize`, bounded
scrollback), the file pane's path and collapsed state, a log surface's buffered lines. Output that
arrives while the tab is in transit is queued in the main process and delivered once, in order.
An embedded viewer (VNC, RDP) carries no snapshot: it reattaches to the session's embed tunnel.

**6. A tab is never lost.** If the child exits without handing its tab back — a crash, a kill from
Task Manager, a broken pipe — the main process returns the tab to the grid with the last snapshot
it has. When the main process exits, every child sees its pipe close and exits too.

**7. Locking the vault returns every detached tab to the main window first**, with each window's
latest snapshot, and closes the windows. The lock then proceeds as before (it closes every session
and local terminal), so the reconnect machinery finds the tabs where it always has. A child that
does not answer in time is closed and its tab returned with the snapshot the hub already holds.

**8. Closing a detached window with the OS close button asks**: return to the main window,
disconnect, or cancel. A misclick on the wrong X must not cost a session.

**9. Dragging between windows is Windows-only.** Dragging a tab out of the main window detaches it
at the drop point; dragging a detached window over the main window and releasing it returns the tab.
The child learns about its own move through a window-procedure subclass (`WM_MOVING`,
`WM_EXITSIZEMOVE`). Wayland gives an application no way to know where its windows are, so on Linux
detaching and returning are done with buttons and the tree's context menu only.

## Consequences

- Each detached window is a WebView instance and a process: roughly the memory of a second copy of
  the UI. That is the price of point 1 and is paid only while a window is open.
- Every backend event now passes through `AppAPI.emit`. An architecture test forbids calling the
  Wails emitter around it, because an event that skips the funnel silently never reaches a detached
  window.
- A detached terminal does not take part in multi-input groups or in Ctrl+Tab cycling of the main
  window: both are features of one window's tab set.
- The child's call surface is the main window's call surface. A future RPC that must not be
  reachable from a detached window has to be added to the deny-list deliberately.
