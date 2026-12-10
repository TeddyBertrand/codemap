package codemap

import (
	"bytes"
	"path"
	"strings"
)

// OutputFile is the generated map, which never lists itself.
const OutputFile = "CODEMAP.md"

// IgnoreFile holds repo-specific exclusions, one pattern per line.
const IgnoreFile = ".codemapignore"

// binarySniffLen is how much of a file is checked for a NUL byte, the same test Git uses to call a file binary.
const binarySniffLen = 8000

// generatedHeadLines is how many leading lines are searched for a "generated, do not edit" marker.
const generatedHeadLines = 5

// lockfiles are machine-written dependency pins: large, unreadable and never what an agent looks for.
var lockfiles = map[string]bool{
	"go.sum":            true,
	"package-lock.json": true,
	"yarn.lock":         true,
	"pnpm-lock.yaml":    true,
	"Cargo.lock":        true,
	"poetry.lock":       true,
	"Gemfile.lock":      true,
}

// ignoreRules are the parsed lines of .codemapignore.
type ignoreRules struct {
	patterns []string
}

// parseIgnore reads .codemapignore: blank lines and # comments are skipped. A pattern ending in "/" is a
// directory prefix from the repository root. A pattern with no "/" is a glob on the file name at any depth.
// Any other pattern is a glob on the whole path.
func parseIgnore(content []byte) ignoreRules {
	var r ignoreRules
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r.patterns = append(r.patterns, line)
	}
	return r
}

// ignoreRulesOf returns the rules of the .codemapignore among files, or none.
func ignoreRulesOf(files []File) ignoreRules {
	for _, f := range files {
		if f.Path == IgnoreFile {
			return parseIgnore(f.Content)
		}
	}
	return ignoreRules{}
}

// matches reports whether p is excluded by any rule.
func (r ignoreRules) matches(p string) bool {
	for _, pat := range r.patterns {
		switch {
		case strings.HasSuffix(pat, "/"):
			if strings.HasPrefix(p, pat) {
				return true
			}
		case !strings.Contains(pat, "/"):
			if ok, _ := path.Match(pat, path.Base(p)); ok {
				return true
			}
		default:
			if ok, _ := path.Match(pat, p); ok {
				return true
			}
		}
	}
	return false
}

// skip reports whether f stays out of the map: the map itself, lockfiles, ignored paths, binary files and
// files that say they are generated.
func skip(f File, rules ignoreRules) bool {
	return f.Path == OutputFile ||
		lockfiles[path.Base(f.Path)] ||
		rules.matches(f.Path) ||
		isBinary(f.Content) ||
		isGenerated(f.Content)
}

// isBinary reports whether the start of content holds a NUL byte.
func isBinary(content []byte) bool {
	head := content
	if len(head) > binarySniffLen {
		head = head[:binarySniffLen]
	}
	return bytes.IndexByte(head, 0) >= 0
}

// isGenerated reports whether one of the first lines carries the `Code generated ... DO NOT EDIT` marker.
func isGenerated(content []byte) bool {
	for i, line := range bytes.SplitN(content, []byte("\n"), generatedHeadLines+1) {
		if i == generatedHeadLines {
			break
		}
		if bytes.Contains(line, []byte("Code generated")) && bytes.Contains(line, []byte("DO NOT EDIT")) {
			return true
		}
	}
	return false
}
