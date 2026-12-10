package codemap

import (
	"bytes"
	"fmt"
	"strings"
)

// driftLimit caps how many differing lines Drift prints per side.
const driftLimit = 20

// StagedMap returns the CODEMAP.md content in files and whether it is tracked at all.
func StagedMap(files []File) ([]byte, bool) {
	for _, f := range files {
		if f.Path == OutputFile {
			return f.Content, true
		}
	}
	return nil, false
}

// Drift compares the committed map with the expected one and returns "" when they are identical, else a
// short report of the lines only one side has. Line order is not shown, only what is missing or stale.
func Drift(committed, expected []byte) string {
	if bytes.Equal(committed, expected) {
		return ""
	}
	have := lineCounts(committed)
	want := lineCounts(expected)
	var b strings.Builder
	report(&b, "-", committed, want)
	report(&b, "+", expected, have)
	if b.Len() == 0 {
		return "same lines in a different order or with different line endings\n"
	}
	return b.String()
}

// lineCounts counts how often each line occurs in content.
func lineCounts(content []byte) map[string]int {
	m := map[string]int{}
	for _, l := range strings.Split(string(content), "\n") {
		m[l]++
	}
	return m
}

// report writes up to driftLimit lines of content that the other side lacks, each with the marker prefix.
func report(b *strings.Builder, marker string, content []byte, other map[string]int) {
	seen := map[string]int{}
	shown := 0
	for _, l := range strings.Split(string(content), "\n") {
		seen[l]++
		if seen[l] <= other[l] || l == "" {
			continue
		}
		if shown == driftLimit {
			fmt.Fprintf(b, "%s ...\n", marker)
			return
		}
		fmt.Fprintf(b, "%s %s\n", marker, l)
		shown++
	}
}
