package main

import (
	"flag"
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

func TestRequirePositionalArgsHelpers(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	_ = fs.Parse([]string{"a"})

	ok, code := systemHost().requireExactPositionalArgsOrExit(fs, 0, "usage")
	if ok || code != 2 {
		t.Fatalf("requireExactPositionalArgsOrExit(0) ok=%v code=%d, want false/2", ok, code)
	}

	ok, code = systemHost().requireExactPositionalArgsOrExit(fs, 1, "usage")
	if !ok || code != 0 {
		t.Fatalf("requireExactPositionalArgsOrExit ok=%v code=%d, want true/0", ok, code)
	}

	ok, code = systemHost().requireMinPositionalArgsOrExit(fs, 2, "usage")
	if ok || code != 2 {
		t.Fatalf("requireMinPositionalArgsOrExit ok=%v code=%d, want false/2", ok, code)
	}
}
