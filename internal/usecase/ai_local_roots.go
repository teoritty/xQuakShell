package usecase

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"xquakshell/internal/domain"
)

// aiStagingDirName is the directory under the application's data directory that holds what the AI
// tools downloaded. It sits with the vault rather than with the user's project because it is
// application-owned state an agent produced, and one directory per session because a file pulled down
// against one connection must not be readable back through another connection's tools, where a
// different session's confirmation history applies.
const aiStagingDirName = "ai-staging"

// errAIStagingUnwired is a wiring state, not a user decision: a broker with no data directory or no
// staging store cannot promise an owner-only directory, so it refuses instead of handing the transfer
// service a path resolved against the process's working directory.
var errAIStagingUnwired = errors.New("AI staging directory is not wired")

// aiStagingStore creates the broker's local staging directories.
//
// It is deliberately not domain.HostFileSystem: that port is the user's own file manager (ADR-007) and
// creates a directory at 0755, the mode a person browsing their own disk expects. A staging directory
// holds what an agent pulled off a remote machine into this user's profile without anybody naming the
// file, so it is owner-only - and internal/usecase may not call os.Mkdir* itself, which is why the mode
// promise lives with the adapter rather than with the caller.
type aiStagingStore interface {
	CreateStagingDir(dirPath string) error
}

// checkLocalRoot resolves candidate against root and returns it only when it stays inside root.
//
// The rule lives here, once, for both local tools: a check per tool is how a local-path jail grows a
// hole, because the third tool is the one that forgets it. It is written against the stdlib rather than
// against internal/pkg/pathsafe, which holds the same rule for the plugin sandbox, because the usecase
// layer may import only safego from internal/pkg (§1) - so the two implementations are kept the same
// shape (Rel-based containment, then resolution of the part that exists on disk) deliberately rather
// than by accident.
//
// filepath.Rel carries the case rule and should not be replaced with a text prefix: on Windows it
// compares case-insensitively, because C:\Proj and c:\proj name one directory there, and on a
// case-sensitive filesystem it does not, which is what stops PROJ from being accepted as a spelling of
// Proj. A prefix comparison would pass both - project-evil is inside project only as text.
func checkLocalRoot(root, candidate string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("%w: this door has no local directory", domain.ErrAIPathOutsideRoot)
	}
	rootAbs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("%w: the directory this door stands on cannot be resolved", domain.ErrAIPathOutsideRoot)
	}
	target := filepath.Clean(candidate)
	if !filepath.IsAbs(target) {
		target = filepath.Join(rootAbs, target)
	}
	if target, err = filepath.Abs(target); err != nil {
		return "", fmt.Errorf("%w: the requested path cannot be resolved", domain.ErrAIPathOutsideRoot)
	}
	if !underRoot(rootAbs, target) {
		return "", localPathOutsideRoot()
	}
	// The spelling that is textually inside the root can still name something outside it through a
	// symlink, so what exists on disk is resolved and measured again. A path with nothing on disk yet
	// has no link to follow, and the containment of the text is all there is to check.
	// The spelling that is textually inside the root can still name something outside it through a
	// link, so what exists on disk is resolved and measured again. A path with nothing on disk yet
	// has no link to follow, and the containment of the text is all there is to check.
	//
	// What this cannot catch on Windows is an NTFS junction: Go's resolver follows a reparse point
	// marked as a symlink and returns a mount point unchanged, and telling one apart needs the reparse
	// attribute, which internal/usecase is not allowed to ask the filesystem for (ADR-007 puts that
	// check in the zone port). This is therefore defence in depth for a tool argument; the authoritative
	// containment of a link planted inside a root is the host-filesystem port the transfer runs
	// through, which is where the file-roots decision in ADR-025 puts it.
	resolved := resolveExistingPrefix(target)
	if !underRoot(resolveExistingPrefix(rootAbs), resolved) {
		return "", localPathOutsideRoot()
	}
	return resolved, nil
}

func localPathOutsideRoot() error {
	return fmt.Errorf("%w: the path leaves the directory this door stands on", domain.ErrAIPathOutsideRoot)
}

// underRoot reports whether target is root itself or a descendant of it, comparing path elements rather
// than characters.
func underRoot(root, target string) bool {
	if root == target {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveExistingPrefix resolves the deepest element of path that exists on disk and re-joins the part
// below it verbatim. Resolving only the existing prefix is what keeps a not-yet-created file usable:
// EvalSymlinks reports an error for a path that does not exist, and treating that as an escape would
// refuse the staging directory before this package has had the chance to create it.
func resolveExistingPrefix(path string) string {
	for probe := path; ; probe = filepath.Dir(probe) {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			return filepath.Clean(filepath.Join(resolved, strings.TrimPrefix(path, probe)))
		}
		if parent := filepath.Dir(probe); parent == probe {
			return filepath.Clean(path)
		}
	}
}

// doorLocalRoot is the directory the asking door stands on, or the empty string when it stands on none.
// A chat panel carries the path of the user's own file pane. The bridge's declared root is honoured only
// while the user left the MCP root enabled, because that setting is the user's answer to whether an
// external harness may reach this machine's disk at all: with it off, a root the harness named is not a
// root the user granted, and there is nothing to measure a path against.
func doorLocalRoot(o domain.AIOrigin, ai domain.AISettings) string {
	if o.Door == domain.AIDoorMCP && !ai.MCPRootEnabled {
		return ""
	}
	return o.LocalRoot
}

// localGate is the front half of both local tools: the gate every AI call runs, the door's scope, and
// the door's local root - all before a human is asked. A dialog about a write whose destination nobody
// has chosen is a question the user cannot answer, and approving one teaches them that the next dialog
// needs reading either.
//
// It returns the audit skeleton with the verdict left at deny until the policy has been consulted, and
// the settings it read, so the caller's policy step does not read the vault a third time.
func (b *AIBroker) localGate(call aiToolCall) (domain.AIOpAudit, domain.AISettings, error) {
	op := domain.AIOpAudit{
		Origin:    call.origin,
		Tool:      call.tool,
		Class:     domain.AIOpWrite,
		SessionID: call.sessionID,
		Verdict:   domain.AIVerdictDeny,
	}
	if err := b.checkAccess(call.origin, call.sessionID); err != nil {
		return op, domain.AISettings{}, b.refuse(op, "target is outside this door's scope", err)
	}
	ai, err := b.enabledSettings()
	if err != nil {
		return op, domain.AISettings{}, b.refuse(op, "AI is not available", err)
	}
	if doorLocalRoot(call.origin, ai) == "" {
		return op, ai, b.refuse(op, "this door has no local directory", domain.ErrAIPathOutsideRoot)
	}
	return op, ai, nil
}

// stagingDir is where a download for one session lands. The session id is appended, not interpolated
// into a format string, so filepath.Join can see it as one path element: stagingDirFor is what checks
// that an id arriving from a door cannot use it to climb out.
func (b *AIBroker) stagingDir(sessionID string) string {
	return filepath.Join(b.stagingRoot(), sessionID)
}

func (b *AIBroker) stagingRoot() string {
	return filepath.Join(b.dataDir, aiStagingDirName)
}

// stagingDirFor is the containment check for the per-session staging directory. The directory is named
// by this package, but the id inside it comes from the door, so an id carrying separators is an escape
// like any other - and it is refused here, before the store is asked to create anything, so a refusal
// leaves no directory behind.
func (b *AIBroker) stagingDirFor(sessionID string) (string, error) {
	if b.dataDir == "" || b.staging == nil {
		return "", errAIStagingUnwired
	}
	return checkLocalRoot(b.stagingRoot(), b.stagingDir(sessionID))
}
