package codemap

import (
	"bytes"
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultMaxDesc is the longest first sentence, in characters, that Require accepts unless told otherwise.
const DefaultMaxDesc = 100

// statusRenamed and statusCopied start the status of a renamed or copied entry in `git diff --name-status`.
const (
	statusRenamed = 'R'
	statusCopied  = 'C'
	statusPure    = "100"
)

// Problem is one staged file whose description is missing or too long.
type Problem struct {
	Path, Msg string
}

// String formats a problem as `path: message`. A path with control characters is quoted so it stays on one line.
func (p Problem) String() string {
	name := p.Path
	if strings.ContainsFunc(name, unicode.IsControl) {
		name = strconv.Quote(name)
	}
	return name + ": " + p.Msg
}

// Require returns the problems among the files being committed: those added or modified relative to HEAD,
// so files already in the repository without a header never block a commit. Only files whose type has a
// description syntax are judged, and not those the map skips. The Go `defines ...` fallback does not count.
// It reads the index Git uses for the current command, so it works from a pre-commit hook with a temporary index.
func Require(root string, files []File, maxDesc int) ([]Problem, error) {
	changed, err := changedPaths(root)
	if err != nil {
		return nil, err
	}
	rules := ignoreRulesOf(files)
	byPath := make(map[string]File, len(files))
	for _, f := range files {
		byPath[f.Path] = f
	}
	var problems []Problem
	for _, p := range changed {
		f, ok := byPath[p]
		if !ok || skip(f, rules) || len(bytes.TrimSpace(f.Content)) == 0 {
			continue
		}
		if msg := judge(f, maxDesc); msg != "" {
			problems = append(problems, Problem{Path: f.Path, Msg: msg})
		}
	}
	return problems, nil
}

// judge returns what is wrong with the description of f, or "" when it is fine or the type has none.
func judge(f File, maxDesc int) string {
	desc, known := sourceDescription(f.Path, f.Content)
	if !known {
		return ""
	}
	if desc == "" {
		if strings.EqualFold(path.Ext(f.Path), ".md") {
			return "no heading; add a '# title' line saying what this file is for"
		}
		return "no leading comment; add one line saying what this file is for"
	}
	if n := utf8.RuneCountInString(desc); n > maxDesc {
		return fmt.Sprintf("first sentence is %d characters, over the limit of %d; shorten it", n, maxDesc)
	}
	return ""
}

// changedPaths lists the paths the index adds or modifies relative to HEAD (or to nothing before the first
// commit). A rename that changes nothing else is not listed: the file already existed.
func changedPaths(root string) ([]string, error) {
	out, err := runGit(root, "diff", "--cached", "--no-ext-diff", "--ignore-submodules", "-M",
		"--diff-filter=ACMR", "--name-status", "-z")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(string(out), "\x00")
	var paths []string
	for i := 0; i+1 < len(fields); {
		status := fields[i]
		if status[0] == statusRenamed || status[0] == statusCopied {
			if i+2 >= len(fields) {
				return nil, fmt.Errorf("unexpected git diff record %q", fields[i:])
			}
			if status[0] != statusRenamed || status[1:] != statusPure {
				paths = append(paths, fields[i+2])
			}
			i += 3
			continue
		}
		paths = append(paths, fields[i+1])
		i += 2
	}
	return paths, nil
}
