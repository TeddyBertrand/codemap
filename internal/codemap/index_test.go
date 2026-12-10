package codemap

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// git runs a git command in dir and fails the test on error. Global and system config are ignored so a
// developer's hooks, aliases or autocrlf cannot change the result.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// newRepo creates an empty repository with a committer identity.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.name", "t")
	git(t, dir, "config", "user.email", "t@example.com")
	return dir
}

// put writes a file in the working tree, creating directories.
func put(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// staged returns path -> content of the index of dir.
func staged(t *testing.T, dir string) map[string]string {
	t.Helper()
	files, err := StagedFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, f := range files {
		m[f.Path] = string(f.Content)
	}
	return m
}

// paths returns the sorted keys of m.
func paths(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestStagedFilesReadsTheIndexNotTheWorkingTree checks the core promise: a modified but unstaged file shows
// its staged content, and an unstaged new file is absent.
func TestStagedFilesReadsTheIndexNotTheWorkingTree(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "a.txt", "staged\n")
	git(t, dir, "add", "a.txt")
	put(t, dir, "a.txt", "staged\nthen edited, not staged\n")
	put(t, dir, "untracked.txt", "x\n")

	got := staged(t, dir)
	if got["a.txt"] != "staged\n" {
		t.Errorf("a.txt = %q, want the staged content", got["a.txt"])
	}
	if _, ok := got["untracked.txt"]; ok {
		t.Error("untracked file listed")
	}
}

// TestStagedFilesFollowsStagedChanges checks staged additions, modifications, deletions and renames, before
// and after a commit.
func TestStagedFilesFollowsStagedChanges(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "keep.txt", "v1\n")
	put(t, dir, "gone.txt", "bye\n")
	put(t, dir, "old-name.txt", "same content here\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "init")

	put(t, dir, "keep.txt", "v2\n")
	put(t, dir, "new.txt", "new\n")
	git(t, dir, "add", "keep.txt", "new.txt")
	git(t, dir, "rm", "-q", "gone.txt")
	git(t, dir, "mv", "old-name.txt", "new-name.txt")

	got := staged(t, dir)
	want := []string{"keep.txt", "new-name.txt", "new.txt"}
	if g := paths(got); strings.Join(g, ",") != strings.Join(want, ",") {
		t.Errorf("paths = %v, want %v", g, want)
	}
	if got["keep.txt"] != "v2\n" || got["new-name.txt"] != "same content here\n" {
		t.Errorf("contents wrong: %v", got)
	}
}

// TestStagedFilesUnusualNames checks paths with spaces, quotes, a backslash, unicode and a newline, which
// plain `git ls-files` would quote or split. Windows cannot create the quote, backslash and newline names.
func TestStagedFilesUnusualNames(t *testing.T) {
	names := []string{"with space.txt", "dir with space/in side.txt", "uni-é-日本.txt", "back`tick.txt", "-dash.txt"}
	if runtime.GOOS != "windows" {
		names = append(names, "new\nline.txt", `back\slash.txt`, `quo"te.txt`)
	}
	dir := newRepo(t)
	for _, n := range names {
		put(t, dir, n, "content of "+n+"\n")
	}
	git(t, dir, "add", "-A")

	got := staged(t, dir)
	if len(got) != len(names) {
		t.Fatalf("got %d files %v, want %d", len(got), paths(got), len(names))
	}
	for _, n := range names {
		if got[n] != "content of "+n+"\n" {
			t.Errorf("%q = %q", n, got[n])
		}
	}
}

// TestStagedFilesSkipsSymlinksAndEmptyDirs checks that symlinks are not listed and empty directories, which
// Git cannot track, never appear.
func TestStagedFilesSkipsSymlinksAndEmptyDirs(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "real.txt", "r\n")
	if err := os.MkdirAll(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("symlinks not available:", err)
	}
	git(t, dir, "add", "-A")

	if g := paths(staged(t, dir)); strings.Join(g, ",") != "real.txt" {
		t.Errorf("paths = %v, want only real.txt", g)
	}
}

// TestStagedFilesEmptyRepo checks that a repository with nothing staged gives an empty list, not an error.
func TestStagedFilesEmptyRepo(t *testing.T) {
	if got := staged(t, newRepo(t)); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// TestStagedFilesRefusesUnmergedEntries checks that a merge conflict is an error, not a silent guess.
func TestStagedFilesRefusesUnmergedEntries(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "f.txt", "base\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "other")
	put(t, dir, "f.txt", "other\n")
	git(t, dir, "commit", "-q", "-am", "other")
	git(t, dir, "checkout", "-q", "main")
	put(t, dir, "f.txt", "main\n")
	git(t, dir, "commit", "-q", "-am", "main")
	cmd := exec.Command("git", "-C", dir, "merge", "other")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if err := cmd.Run(); err == nil {
		t.Fatal("expected a conflict")
	}

	_, err := StagedFiles(dir)
	if err == nil || !strings.Contains(err.Error(), "f.txt") {
		t.Errorf("err = %v, want an unmerged error naming f.txt", err)
	}
}

// TestStagedFilesNormalizesLineEndings checks that CRLF working files are counted as the index stores them,
// so Windows checkouts and CI agree.
func TestStagedFilesNormalizesLineEndings(t *testing.T) {
	dir := newRepo(t)
	git(t, dir, "config", "core.autocrlf", "true")
	put(t, dir, "w.txt", "a\r\nb\r\n")
	git(t, dir, "add", "w.txt")

	if got := staged(t, dir)["w.txt"]; got != "a\nb\n" {
		t.Errorf("content = %q, want LF endings from the index", got)
	}
}

// TestRepoRoot checks that a subdirectory resolves to the top level and a non-repository is an error.
func TestRepoRoot(t *testing.T) {
	dir := newRepo(t)
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := RepoRoot(sub)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if g, _ := filepath.EvalSymlinks(got); g != want {
		t.Errorf("root = %q, want %q", got, want)
	}
	if _, err := RepoRoot(t.TempDir()); err == nil {
		t.Error("a directory outside any repository must be an error")
	}
}
