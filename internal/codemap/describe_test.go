package codemap

import (
	"strings"
	"testing"
)

// TestDescribe checks the description of each file type: leading comments, directives, headings, the Go
// fallback and the cases that must stay empty.
func TestDescribe(t *testing.T) {
	tests := []struct {
		name, path, content, want string
	}{
		{"go package comment", "a/x.go", "// Package x does a thing. It also does more.\npackage x\n", "Package x does a thing."},
		{"go multiline comment joins lines", "x.go", "// Pool keeps\n// workers warm. More.\npackage x\n", "Pool keeps workers warm."},
		{"go block comment", "x.go", "/*\n * Block text here.\n * More.\n */\npackage x\n", "Block text here."},
		{"go skips build constraint", "x.go", "//go:build linux\n\n// Linux only helpers.\npackage x\n", "Linux only helpers."},
		{"go licence header is not a description", "x.go", "// Copyright 2026 Someone.\npackage x\n\nfunc Run() {}\n", "defines Run"},
		{"go fallback lists names exported first", "x.go", "package x\n\nfunc helper() {}\n\ntype Pool struct{}\n\nfunc (p *Pool) Run() {}\n", "defines Pool, Pool.Run, helper"},
		{"go fallback caps the list", "x.go", "package x\nfunc A(){}\nfunc B(){}\nfunc C(){}\nfunc D(){}\nfunc E(){}\nfunc F(){}\n", "defines A, B, C, D, E +1"},
		{"go test file lists tests", "x_test.go", "package x\n\nfunc helper() {}\n\nfunc TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {}\n", "tests TestA, TestB"},
		{"go with nothing declared", "x.go", "package x\n", ""},
		{"go that does not parse", "x.go", "package x\nfunc (\n", ""},
		{"abbreviation does not end the sentence", "x.go", "// Use e.g. the pool. Then stop.\npackage x\n", "Use e.g. the pool."},
		{"version number does not end the sentence", "x.sh", "# Needs go 1.23 or newer. Run it.\n", "Needs go 1.23 or newer."},
		{"shell skips shebang", "run.sh", "#!/usr/bin/env bash\n# Run it locally. See docs.\nset -e\n", "Run it locally."},
		{"shell without comment", "run.sh", "#!/bin/sh\nset -e\n", ""},
		{"dockerfile skips syntax directive", "images/Dockerfile", "# syntax=docker/dockerfile:1\n# Worker image.\nFROM x\n", "Worker image."},
		{"yaml skips document marker", "c.yml", "---\n# CI config.\non: push\n", "CI config."},
		{"yaml without comment", "c.yml", "name: x\n", ""},
		{"terraform accepts both markers", "m.tf", "// Network for the host.\nresource \"x\" \"y\" {}\n", "Network for the host."},
		{"js line comment", "a.js", "// Prices are integer cents.\n\n/** doc */\n", "Prices are integer cents."},
		{"js doc block", "a.js", "/**\n * Totals a cart.\n */\n", "Totals a cart."},
		{"markdown first heading", "README.md", "# Project\n\n## Later\n", "Project"},
		{"markdown skips front matter and fences", "d.md", "---\ntitle: x\n---\n```\n# not a heading\n```\n## Real heading ##\n", "Real heading"},
		{"markdown without heading", "d.md", "just text\n", ""},
		{"markdown hash without space is not a heading", "d.md", "#hashtag\n", ""},
		{"shebang sh", ".githooks/pre-commit", "#!/bin/sh\n# Blocks commits that break the build. More.\nset -e\n", "Blocks commits that break the build."},
		{"shebang env bash", "bin/run", "#!/usr/bin/env bash\n# Runs it.\n", "Runs it."},
		{"shebang env with flag", "bin/run", "#!/usr/bin/env -S python3 -u\n# Python tool.\n", "Python tool."},
		{"shebang python", "bin/tool", "#!/usr/bin/python3\n# Python tool.\n", "Python tool."},
		{"shebang ruby", "bin/tool", "#!/usr/bin/ruby\n# Ruby tool.\n", "Ruby tool."},
		{"shebang node", "bin/tool", "#!/usr/bin/env node\n# Node tool.\n", "Node tool."},
		{"shebang then directive", "bin/tool", "#!/bin/sh\n# shellcheck disable=SC2086\n# After the directive.\n", "After the directive."},
		{"shebang only", "bin/tool", "#!/bin/sh\n", ""},
		{"shebang only without newline", "bin/tool", "#!/bin/sh", ""},
		{"shebang binary", "bin/tool", "#!/bin/sh\n# Text.\x00\x01", ""},
		{"no shebang no type", "bin/tool", "# Looks like a script.\n", ""},
		{"shebang not on first line", "bin/tool", "\n#!/bin/sh\n# Late.\n", ""},
		{"unknown extension with shebang is a script", "tools/gen.pl", "#!/usr/bin/perl\n# Perl tool.\n", "Perl tool."},
		{"json has no description", "a.json", "{\"x\": 1}\n", ""},
		{"unknown extension", "a.csv", "# looks like a comment\n", ""},
		{"crlf line endings", "x.go", "// Windows file.\r\npackage x\r\n", "Windows file."},
		{"empty file", "x.go", "", ""},
		{"comment only", "x.sh", "# \n", ""},
		{"long sentence is cut", "x.sh", "# " + strings.Repeat("word ", 40) + "\n", strings.Repeat("word ", 23) + "wo..."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Describe(tc.path, []byte(tc.content))
			if got != tc.want {
				t.Errorf("Describe(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}

// TestDescribeLengthCap checks that a cut description never exceeds the cap, counted in runes.
func TestDescribeLengthCap(t *testing.T) {
	got := Describe("x.sh", []byte("# "+strings.Repeat("é", 300)+"\n"))
	if n := len([]rune(got)); n != maxDescRunes {
		t.Errorf("got %d runes, want %d", n, maxDescRunes)
	}
}
