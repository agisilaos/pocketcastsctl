package main

import (
	"io"
	"os"
	"os/exec"

	"golang.org/x/term"
)

// commandHost holds the process facilities used by one command. A nested
// dispatch inherits its parent's streams. A probe can replace its own output
// without redirecting the process or affecting another command.
type commandHost struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	lookPath       func(string) (string, error)
	getenv         func(string) string
	versionText    string
	isTerminal     func(int) bool
}

func systemHost() commandHost {
	return commandHost{
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
		lookPath: exec.LookPath, getenv: os.Getenv,
		isTerminal:  term.IsTerminal,
		versionText: formatVersion(version, commit, date),
	}
}

// Readers and writers without descriptors are non-interactive.
func terminalFD(stream any) int {
	if f, ok := stream.(*os.File); ok {
		return int(f.Fd())
	}
	return -1
}

func (cli commandHost) stdinIsTTY() bool  { return term.IsTerminal(terminalFD(cli.stdin)) }
func (cli commandHost) stdoutIsTTY() bool { return term.IsTerminal(terminalFD(cli.stdout)) }
func (cli commandHost) playbackTerminal() bool {
	return cli.isTerminal != nil && cli.isTerminal(terminalFD(cli.stdin)) && cli.isTerminal(terminalFD(cli.stdout)) && cli.isTerminal(terminalFD(cli.stderr))
}

type terminalStyle struct{ styled bool }

func (cli commandHost) terminalStyle() terminalStyle {
	termName := cli.getenv("TERM")
	return terminalStyle{styled: cli.getenv("NO_COLOR") == "" && termName != "" && termName != "dumb"}
}

func (v terminalStyle) bold(s string) string {
	if v.styled {
		return "\x1b[1m" + s + "\x1b[0m"
	}
	return s
}

func (v terminalStyle) dim(s string) string {
	if v.styled {
		return "\x1b[2m" + s + "\x1b[0m"
	}
	return s
}
