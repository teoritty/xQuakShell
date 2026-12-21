package usecase

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// seedLocalFile puts a file on disk so a containment test can name a path that really exists: the
// symlink case is only interesting for a path the resolver can actually follow.
func seedLocalFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("seed %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte("seeded"), 0o600); err != nil {
		t.Fatalf("seed %s: %v", path, err)
	}
}

// canonicalRoot asks the check itself for the spelling it gives the root directory, so the expected
// values below are stated against the same resolution the implementation performs rather than against
// a second copy of it that would keep passing after the resolution changed.
func canonicalRoot(t *testing.T, root string) string {
	t.Helper()
	got, err := checkLocalRoot(root, root)
	if err != nil {
		t.Fatalf("the root refused itself: %v", err)
	}
	return got
}

// The root check is the jail every AI local path is measured against, so the boundary cases are the
// test: a path inside the root has to come back in the cleaned form the transfer service runs on, and
// every way of standing outside it - a climb, a sibling whose name merely starts with the root's, an
// absent root - has to be refused.
func TestCheckLocalRootReturnsTheCleanedPathInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	seedLocalFile(t, filepath.Join(root, "notes.txt"))

	got, err := checkLocalRoot(root, filepath.Join(root, "sub", "..", "notes.txt"))
	if err != nil {
		t.Fatalf("a path inside the root was refused: %v", err)
	}
	if want := filepath.Join(canonicalRoot(t, root), "notes.txt"); got != want {
		t.Errorf("resolved path = %q, want %q - the cleaned path is what the transfer runs on", got, want)
	}
}

// A model is handed the tool's argument list, not a path grammar lesson, so a relative name means
// "relative to the directory you are standing on" and stays inside it.
func TestCheckLocalRootResolvesARelativeNameAgainstTheRoot(t *testing.T) {
	root := t.TempDir()

	got, err := checkLocalRoot(root, filepath.Join("sub", "..", "notes.txt"))
	if err != nil {
		t.Fatalf("a relative name inside the root was refused: %v", err)
	}
	if want := filepath.Join(canonicalRoot(t, root), "notes.txt"); got != want {
		t.Errorf("resolved path = %q, want %q", got, want)
	}
}

func TestCheckLocalRootRefusesAPathThatClimbsOutOfTheRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")

	if _, err := checkLocalRoot(root, filepath.Join(root, "..", "secrets.env")); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("a path that climbs out of the root = %v, want domain.ErrAIPathOutsideRoot", err)
	}
}

// The containment test has to compare directories, not strings: a check written as "does the
// candidate start with the root's text" accepts project-evil for a root of project, and project-evil
// is where the keys an injection wants are.
func TestCheckLocalRootRefusesASiblingWhoseNameStartsWithTheRootsName(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")

	if _, err := checkLocalRoot(root, filepath.Join(base, "project-evil", "id_ed25519")); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("a sibling directory sharing the root's prefix = %v, want domain.ErrAIPathOutsideRoot", err)
	}
}

// With no root there is no directory the user ever agreed to let a model reach, so nothing the model
// names is inside it - not even a bare relative name, which is the shape that would otherwise be
// resolved against the process's working directory.
func TestCheckLocalRootRefusesEveryPathWhenTheRootIsEmpty(t *testing.T) {
	inside := filepath.Join(t.TempDir(), "notes.txt")

	if _, err := checkLocalRoot("", inside); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("absolute path with an empty root = %v, want domain.ErrAIPathOutsideRoot", err)
	}
	if _, err := checkLocalRoot("", "notes.txt"); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("relative path with an empty root = %v, want domain.ErrAIPathOutsideRoot; a relative name would otherwise be resolved against the process's own directory", err)
	}
}

// A symlink is the one way a path that is textually inside the root can name a file outside it, so
// the element that exists on disk is resolved and the result measured against the root again.
func TestCheckLocalRootRefusesASymlinkThatLeavesTheRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	seedLocalFile(t, filepath.Join(outside, "id_ed25519"))

	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("this platform will not let an unprivileged test make a symlink: %v", err)
	}
	if _, err := checkLocalRoot(root, filepath.Join(link, "id_ed25519")); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("a symlink out of the root = %v, want domain.ErrAIPathOutsideRoot", err)
	}
}

// A Windows path reaches the broker in whatever case the user or the harness typed it, and there
// C:\Proj and c:\proj are one directory: a check that compared them as strings would refuse an upload
// the user can see sitting in their own folder.
func TestCheckLocalRootMatchesARootSpelledInADifferentCaseOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitive directory names are a Windows filesystem property; folding case elsewhere would accept a sibling directory that only shares the root's name in another case")
	}
	root := `C:\Proj`

	got, err := checkLocalRoot(root, `c:\proj\sub\notes.txt`)
	if err != nil {
		t.Fatalf("a root spelled in another case refused its own contents: %v", err)
	}
	if want := filepath.Join(root, "sub", "notes.txt"); !strings.EqualFold(got, want) {
		t.Errorf("resolved path = %q, want %q", got, want)
	}
}

// The other half of the same rule, and the half that keeps the jail a jail: on a filesystem where
// PROJ and Proj are two directories, a candidate that differs from the root only in case has left it.
func TestCheckLocalRootRefusesADifferentlyCasedSiblingWhereCaseMatters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows PROJ and Proj are one directory, so this candidate is legitimately inside the root there")
	}
	root := filepath.Join(t.TempDir(), "Proj")

	if _, err := checkLocalRoot(root, filepath.Join(root, "..", "PROJ", "id_ed25519")); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("a differently-cased sibling on a case-sensitive filesystem = %v, want domain.ErrAIPathOutsideRoot", err)
	}
}

// The staging directory is the answer to "where did the model's download go", and it is per session on
// purpose: a file pulled down against one connection must not be readable back through another
// connection's tools, where a different session's confirmation history applies.
func TestStagingDirIsOneDirectoryPerSessionUnderTheDataDir(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	root := filepath.Join(h.dataDir, aiStagingDirName)

	first, second := h.broker.stagingDir("s-1"), h.broker.stagingDir("s-2")
	if first == second {
		t.Fatalf("two sessions share the staging directory %q, want one directory each", first)
	}
	for _, want := range []struct{ sessionID, got string }{{"s-1", first}, {"s-2", second}} {
		if expect := filepath.Join(root, want.sessionID); want.got != expect {
			t.Errorf("staging directory for %s = %q, want %q", want.sessionID, want.got, expect)
		}
	}
}
