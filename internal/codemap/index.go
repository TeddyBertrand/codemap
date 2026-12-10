// Package codemap builds CODEMAP.md, a one-line-per-file overview of the repository that coding agents read
// before exploring the source. It reads the Git index, never the working tree, so the map matches what is staged.
package codemap

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// File is one tracked regular file as staged in the Git index.
type File struct {
	Path    string
	Content []byte
}

// Index entry modes that are not regular files; the map lists neither.
const (
	modeSymlink   = "120000"
	modeSubmodule = "160000"
)

// stageMerged is the index stage of an entry with no merge conflict.
const stageMerged = "0"

// lsFilesFields is the number of space-separated fields before the tab in a `git ls-files --stage` entry.
const lsFilesFields = 3

// entry is one parsed line of `git ls-files -z --stage`.
type entry struct {
	oid, path string
}

// RepoRoot returns the top-level directory of the repository containing dir.
func RepoRoot(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// StagedFiles returns every regular file in the index of the repository at root, with its staged content.
// Symlinks and submodules are skipped. Unmerged entries (a merge in progress) are an error, because the
// map of a half-resolved tree would be a guess.
func StagedFiles(root string) ([]File, error) {
	out, err := runGit(root, "ls-files", "-z", "--stage")
	if err != nil {
		return nil, err
	}
	entries, err := parseEntries(out)
	if err != nil {
		return nil, err
	}
	return readBlobs(root, entries)
}

// parseEntries parses NUL-separated `<mode> <oid> <stage>\t<path>` records, so any byte in a path is safe.
func parseEntries(out []byte) ([]entry, error) {
	var entries []entry
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(rec), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != lsFilesFields {
			return nil, fmt.Errorf("unexpected git ls-files record %q", rec)
		}
		if fields[2] != stageMerged {
			return nil, fmt.Errorf("%s has unresolved merge conflicts: resolve them and git add the file", path)
		}
		if fields[0] == modeSymlink || fields[0] == modeSubmodule {
			continue
		}
		entries = append(entries, entry{oid: fields[1], path: path})
	}
	return entries, nil
}

// readBlobs reads each entry's staged content through one long-lived `git cat-file --batch` process.
func readBlobs(root string, entries []entry) (files []File, err error) {
	cmd := exec.Command("git", "-C", root, "cat-file", "--batch")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start git cat-file: %w", err)
	}
	defer func() {
		_ = stdin.Close()
		if werr := cmd.Wait(); werr != nil && err == nil {
			err = fmt.Errorf("git cat-file: %w", werr)
		}
	}()

	r := bufio.NewReader(stdout)
	for _, e := range entries {
		content, err := readBlob(stdin, r, e.oid)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", e.path, err)
		}
		files = append(files, File{Path: e.path, Content: content})
	}
	return files, nil
}

// readBlob asks cat-file for one object and returns its bytes. The reply is a header
// `<oid> <type> <size>` line, then size bytes, then a newline.
func readBlob(w io.Writer, r *bufio.Reader, oid string) ([]byte, error) {
	if _, err := io.WriteString(w, oid+"\n"); err != nil {
		return nil, err
	}
	header, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(header)
	const headerFields = 3
	if len(fields) != headerFields {
		return nil, errors.New("unexpected cat-file reply: " + strings.TrimSpace(header))
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return nil, err
	}
	content := make([]byte, size)
	if _, err := io.ReadFull(r, content); err != nil {
		return nil, err
	}
	if _, err := r.Discard(1); err != nil {
		return nil, err
	}
	return content, nil
}

// runGit runs git in dir and returns its stdout, folding stderr into the error.
func runGit(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
