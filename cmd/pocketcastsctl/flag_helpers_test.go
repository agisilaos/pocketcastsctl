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
	for _, command := range []string{"auth status", "play", "config init", "config show", "local pause", "har summarize", "setup", "doctor explain"} {
		t.Run(command, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.stderr = &shortWriter{limit: 2}
			cli.stdout = io.Discard
			if exit := cli.run(append(strings.Fields(command), "--help")); exit != 1 {
				t.Errorf("truncated help returned %d", exit)
			}
		})
	}
}

func TestFlagHelpIncludesOperands(t *testing.T) {
	for _, topic := range []string{"queue api play", "local play", "queue api rm", "doctor explain", "har summarize", "har graphql"} {
		code, out, diag := runForTest(t, append(strings.Fields(topic), "--help"), "")
		if code != 0 || out != "" || !strings.Contains(diag, usageText[topic]) {
			t.Errorf("missing synopsis for %s", topic)
		}
	}
	code, _, diag := runForTest(t, []string{"har", "summarize", "--unexpected"}, "")
	if code != 2 || strings.Count(diag, "flag provided but not defined") != 1 {
		t.Errorf("flag error reported incorrectly: %q", diag)
	}
}
