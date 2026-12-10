package codemap

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// maxDescRunes caps a description so one long sentence cannot bloat the map.
const maxDescRunes = 120

// ellipsis marks a description cut at maxDescRunes.
const ellipsis = "..."

// definesLimit is how many declared names the Go fallback lists before "+N".
const definesLimit = 5

// style says which comment syntaxes a file type has.
type style struct {
	line  []string
	block bool
}

var (
	slashStyle = style{line: []string{"//"}, block: true}
	hashStyle  = style{line: []string{"#"}}
	// hclStyle is Terraform's: it accepts both line markers and /* */.
	hclStyle = style{line: []string{"#", "//"}, block: true}
)

// stylesByExt maps a lowercase extension to its comment syntax; a type missing here gets no description.
var stylesByExt = map[string]style{
	".go": slashStyle, ".js": slashStyle, ".mjs": slashStyle, ".cjs": slashStyle,
	".ts": slashStyle, ".tsx": slashStyle, ".jsx": slashStyle, ".java": slashStyle,
	".c": slashStyle, ".h": slashStyle, ".cpp": slashStyle, ".rs": slashStyle,
	".sh": hashStyle, ".bash": hashStyle, ".yml": hashStyle, ".yaml": hashStyle,
	".py": hashStyle, ".rb": hashStyle, ".toml": hashStyle, ".mk": hashStyle,
	".example": hashStyle, ".tmpl": hashStyle,
	".tf": hclStyle, ".hcl": hclStyle,
}

// stylesByName covers files known by their whole name.
var stylesByName = map[string]style{
	"Dockerfile": hashStyle, "Makefile": hashStyle,
	".gitignore": hashStyle, ".dockerignore": hashStyle,
}

// directivePrefixes mark comments written for tools, not readers: a shebang, a build constraint, a lint
// or parser directive. They are skipped before and inside the leading comment.
var directivePrefixes = []string{
	"#!", "//go:", "//+build", "// +build", "//line ",
	"# syntax=", "# escape=", "# shellcheck", "# yamllint", "# vim:",
}

// abbreviations end in a dot without ending the sentence.
var abbreviations = map[string]bool{"e.g": true, "i.e": true, "vs": true}

// licenseStarts begin a header that is a licence, not a description of the file.
var licenseStarts = []string{"copyright", "spdx-license-identifier", "licensed under"}

// Describe returns a one-line description of a file, or "" when it has none. Markdown gives its first heading.
// Other known types give the first sentence of the leading comment; Go files without one list the names they
// define (or the tests they hold). A script with no known extension is read as a `#` comment file when it
// opens with a shebang. Nothing is guessed: a file with no such text gets no description.
func Describe(p string, content []byte) string {
	if d, _ := sourceDescription(p, content); d != "" {
		return truncate(d)
	}
	base := path.Base(p)
	if strings.ToLower(path.Ext(base)) == ".go" {
		return goDefines(content, strings.HasSuffix(base, "_test.go"))
	}
	return ""
}

// sourceDescription returns the text the author wrote, uncut: the first Markdown heading or the first
// sentence of the leading comment. known says whether the file type has a syntax to read, so "" with known
// true means the author left the description out.
func sourceDescription(p string, content []byte) (desc string, known bool) {
	base := path.Base(p)
	ext := strings.ToLower(path.Ext(base))
	if ext == ".md" {
		return markdownHeading(content), true
	}
	st, ok := commentStyle(base, ext, content)
	if !ok {
		return "", false
	}
	return leadingComment(content, st), true
}

// commentStyle picks the comment syntax of a file from its name, its extension or, for a file with neither,
// a shebang line.
func commentStyle(base, ext string, content []byte) (style, bool) {
	if st, ok := stylesByName[base]; ok {
		return st, true
	}
	if st, ok := stylesByExt[ext]; ok {
		return st, true
	}
	if hasShebang(content) {
		return hashStyle, true
	}
	return style{}, false
}

// hasShebang reports whether content is a text script opening with `#!`.
func hasShebang(content []byte) bool {
	return bytes.HasPrefix(content, []byte("#!")) && !isBinary(content)
}

// leadingComment returns the first sentence of the comment block that opens the file, after blank lines,
// directives and a YAML document marker.
func leadingComment(content []byte, st style) string {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	i := 0
	for i < len(lines) {
		l := strings.TrimSpace(lines[i])
		if l != "" && l != "---" && !isDirective(l) {
			break
		}
		i++
	}
	if i == len(lines) {
		return ""
	}
	var text []string
	if first := strings.TrimSpace(lines[i]); st.block && strings.HasPrefix(first, "/*") {
		text = blockComment(lines[i:])
	} else {
		text = lineComment(lines[i:], st)
	}
	return sentenceOf(text)
}

// isDirective reports whether a trimmed line is a tool directive.
func isDirective(l string) bool {
	for _, p := range directivePrefixes {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

// lineComment collects the consecutive comment lines at the top of lines, marker removed.
func lineComment(lines []string, st style) []string {
	var text []string
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if isDirective(l) {
			continue
		}
		stripped, ok := stripMarker(l, st)
		if !ok {
			break
		}
		text = append(text, stripped)
	}
	return text
}

// stripMarker removes a line-comment marker and one following space, and reports whether l was a comment.
func stripMarker(l string, st style) (string, bool) {
	for _, m := range st.line {
		if rest, ok := strings.CutPrefix(l, m); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

// blockComment collects the lines of a /* ... */ comment, without the delimiters or leading stars.
func blockComment(lines []string) []string {
	var text []string
	for n, raw := range lines {
		l := strings.TrimSpace(raw)
		if n == 0 {
			l = strings.TrimPrefix(l, "/*")
		}
		end := strings.Contains(l, "*/")
		if end {
			l, _, _ = strings.Cut(l, "*/")
		}
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "*"))
		text = append(text, l)
		if end {
			break
		}
	}
	return text
}

// sentenceOf takes the first paragraph of comment text and returns its first sentence, or "" for a licence
// header or an empty comment.
func sentenceOf(text []string) string {
	var para []string
	for _, l := range text {
		if l == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, l)
	}
	joined := strings.Join(para, " ")
	lower := strings.ToLower(joined)
	for _, p := range licenseStarts {
		if strings.HasPrefix(lower, p) {
			return ""
		}
	}
	return firstSentence(joined)
}

// firstSentence cuts s after the first dot that ends a sentence (followed by a space or the end, and not an
// abbreviation such as "e.g.").
func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for i := 0; i < len(s); i++ {
		if s[i] != '.' || (i+1 < len(s) && s[i+1] != ' ') {
			continue
		}
		if abbreviations[strings.ToLower(lastWord(s[:i]))] {
			continue
		}
		s = s[:i+1]
		break
	}
	return s
}

// lastWord returns the text after the last space in s.
func lastWord(s string) string {
	return s[strings.LastIndex(s, " ")+1:]
}

// truncate cuts s to maxDescRunes runes, ending in an ellipsis when it had to cut.
func truncate(s string) string {
	r := []rune(s)
	if len(r) <= maxDescRunes {
		return s
	}
	return strings.TrimRightFunc(string(r[:maxDescRunes-len(ellipsis)]), unicode.IsSpace) + ellipsis
}

// markdownHeading returns the first heading outside front matter and code fences, or "".
func markdownHeading(content []byte) string {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	i := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i = 1; i < len(lines) && strings.TrimSpace(lines[i]) != "---"; i++ {
		}
		i++
	}
	fenced := false
	for ; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced || !strings.HasPrefix(l, "#") {
			continue
		}
		hashes := len(l) - len(strings.TrimLeft(l, "#"))
		const maxHeadingLevel = 6
		rest := l[hashes:]
		if hashes > maxHeadingLevel || !strings.HasPrefix(rest, " ") {
			continue
		}
		return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest), "#"))
	}
	return ""
}

// testNames keeps the test, benchmark, fuzz and example functions among names.
func testNames(names []string) []string {
	var out []string
	for _, n := range names {
		for _, p := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
			if strings.HasPrefix(n, p) {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

// goDefines lists the top-level types, functions, constants and variables a Go file declares: exported
// names first, each group in source order, at most definesLimit of them. A test file lists its tests instead,
// since its helpers say little. It returns "" when the file does not parse or declares nothing worth listing.
func goDefines(content []byte, isTestFile bool) string {
	f, err := parser.ParseFile(token.NewFileSet(), "", content, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	var names []string
	for _, d := range f.Decls {
		names = append(names, declNames(d)...)
	}
	verb := "defines"
	if tests := testNames(names); len(tests) > 0 && isTestFile {
		verb, names = "tests", tests
	}
	sort.SliceStable(names, func(a, b int) bool { return isExported(names[a]) && !isExported(names[b]) })
	if len(names) == 0 {
		return ""
	}
	shown := names
	if len(shown) > definesLimit {
		shown = shown[:definesLimit]
	}
	out := verb + " " + strings.Join(shown, ", ")
	if extra := len(names) - len(shown); extra > 0 {
		out += " +" + strconv.Itoa(extra)
	}
	return out
}

// declNames returns the names one top-level declaration introduces. Methods read as Type.Method.
func declNames(d ast.Decl) []string {
	var names []string
	switch d := d.(type) {
	case *ast.FuncDecl:
		name := d.Name.Name
		if name == "init" || name == "main" || name == "_" {
			return nil
		}
		if d.Recv != nil && len(d.Recv.List) > 0 {
			name = recvName(d.Recv.List[0].Type) + "." + name
		}
		names = append(names, name)
	case *ast.GenDecl:
		for _, s := range d.Specs {
			switch s := s.(type) {
			case *ast.TypeSpec:
				names = append(names, s.Name.Name)
			case *ast.ValueSpec:
				for _, n := range s.Names {
					if n.Name != "_" {
						names = append(names, n.Name)
					}
				}
			}
		}
	}
	return names
}

// recvName returns the type name of a method receiver, looking through pointers and type parameters.
func recvName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return recvName(e.X)
	case *ast.IndexExpr:
		return recvName(e.X)
	case *ast.IndexListExpr:
		return recvName(e.X)
	case *ast.Ident:
		return e.Name
	}
	return "?"
}

// isExported reports whether a name, or the method part of Type.Method, starts upper case.
func isExported(name string) bool {
	if _, m, ok := strings.Cut(name, "."); ok {
		name = m
	}
	r := []rune(name)
	return len(r) > 0 && unicode.IsUpper(r[0])
}
