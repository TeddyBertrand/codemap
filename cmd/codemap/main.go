// Command codemap writes CODEMAP.md from the files staged in the Git index, or with -check verifies that the
// committed copy is current without changing anything.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/TeddyBertrand/codemap/internal/codemap"
)

// Exit codes: drift is a normal answer from -check, anything else is a failure to run.
const (
	exitOK    = 0
	exitDrift = 1
	exitError = 2
)

// outputPerm is the mode of a newly created CODEMAP.md.
const outputPerm = 0o644

// defaultRunCmd is how the map names the command that regenerates it when -cmd is not given.
const defaultRunCmd = "codemap"

// main runs the tool in the current directory and exits with its code.
func main() {
	os.Exit(run(os.Args[1:], ".", os.Stderr))
}

// errDrift means -check found the committed map out of date; the report was already printed.
var errDrift = errors.New("codemap is out of date")

// run executes the tool for the repository containing dir, reports to stderr and returns the exit code.
func run(args []string, dir string, stderr io.Writer) int {
	fs := flag.NewFlagSet("codemap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "verify the committed CODEMAP.md is current instead of writing it")
	runCmd := fs.String("cmd", defaultRunCmd, "command developers run to regenerate the map, shown in the map and in -check output")
	if err := fs.Parse(args); err != nil {
		return exitError
	}
	if err := execute(dir, *check, *runCmd, stderr); err != nil {
		if errors.Is(err, errDrift) {
			return exitDrift
		}
		fmt.Fprintln(stderr, "codemap:", err)
		return exitError
	}
	return exitOK
}

// execute builds the map from the staged files and either writes it or checks it against the committed one.
func execute(dir string, check bool, runCmd string, stderr io.Writer) error {
	root, err := codemap.RepoRoot(dir)
	if err != nil {
		return err
	}
	files, err := codemap.StagedFiles(root)
	if err != nil {
		return err
	}
	want := codemap.Build(files, runCmd)
	if check {
		return verify(files, want, runCmd, stderr)
	}
	return write(filepath.Join(root, codemap.OutputFile), want)
}

// verify compares the committed map with want and prints how to fix a difference.
func verify(files []codemap.File, want []byte, runCmd string, stderr io.Writer) error {
	hint := fmt.Sprintf("run '%s' after git add, then commit %s", runCmd, codemap.OutputFile)
	committed, tracked := codemap.StagedMap(files)
	if !tracked {
		return fmt.Errorf("%s is not tracked: %s", codemap.OutputFile, hint)
	}
	drift := codemap.Drift(committed, want)
	if drift == "" {
		return nil
	}
	fmt.Fprintf(stderr, "%s is out of date (- committed, + expected):\n%s\n%s\n", codemap.OutputFile, drift, hint)
	return errDrift
}

// write replaces the file at p with content, leaving it untouched when it already matches.
func write(p string, content []byte) error {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, content) {
		return nil
	}
	return os.WriteFile(p, content, outputPerm)
}
