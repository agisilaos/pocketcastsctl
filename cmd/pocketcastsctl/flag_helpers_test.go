package main

import (
	"flag"
	"io"
	"strings"
	"testing"
)

func TestParseFlagsOrExit(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Run("success", func(t *testing.T) {
		fs := flag.NewFlagSet("x", flag.ContinueOnError)
		v := fs.String("v", "", "")
		ok, code := cli.parseFlagsOrExit(fs, []string{"--v", "ok"})
		if !ok || code != 0 {
			t.Fatalf("ok=%v code=%d, want ok=true code=0", ok, code)
		}
		if *v != "ok" {
			t.Fatalf("v=%q, want ok", *v)
		}
	})

	t.Run("parse error", func(t *testing.T) {
		fs := flag.NewFlagSet("x", flag.ContinueOnError)
		ok, code := cli.parseFlagsOrExit(fs, []string{"--unknown"})
		if ok || code != 2 {
			t.Fatalf("ok=%v code=%d, want ok=false code=2", ok, code)
		}
	})
}

func TestRequireExactPositionalArgsOrExit(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	_ = fs.Parse([]string{"a"})

	ok, code := systemHost().requireExactPositionalArgsOrExit(fs, 0)
	if ok || code != 2 {
		t.Fatalf("requireExactPositionalArgsOrExit(0) ok=%v code=%d, want false/2", ok, code)
	}

	ok, code = systemHost().requireExactPositionalArgsOrExit(fs, 1)
	if !ok || code != 0 {
		t.Fatalf("requireExactPositionalArgsOrExit ok=%v code=%d, want true/0", ok, code)
	}
}

func TestFlagHelpShortWrites(t *testing.T) {
	for _, command := range []string{"auth status", "play", "config show", "pause", "setup", "doctor explain"} {
		t.Run(command, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.stdout = &shortWriter{limit: 2}
			cli.stderr = io.Discard
			if exit := cli.run(append(strings.Fields(command), "--help")); exit != 1 {
				t.Errorf("truncated help returned %d", exit)
			}
		})
	}
}

func TestFlagHelpIncludesOperands(t *testing.T) {
	for _, topic := range []string{"play", "web play", "queue rm", "doctor explain"} {
		code, out, diag := runForTest(t, append(strings.Fields(topic), "--help"), "")
		if code != 0 || diag != "" || !strings.Contains(out, usageText[topic]) {
			t.Errorf("missing synopsis for %s", topic)
		}
	}
	code, out, diag := runForTest(t, []string{"queue", "add", "--unexpected"}, "")
	if code != 2 || out != "" || strings.Count(diag, "flag provided but not defined") != 1 {
		t.Errorf("flag error reported incorrectly: %q", diag)
	}
}

func TestHelpStreams(t *testing.T) {
	for topic := range usageText {
		for _, option := range []string{"-h", "--help"} {
			args := append(strings.Fields(topic), option)
			code, out, diag := runForTest(t, args, "")
			if code != 0 || out == "" || diag != "" {
				t.Errorf("%v: exit %d, stdout %d bytes, stderr %d bytes", args, code, len(out), len(diag))
			}
		}
	}
}
