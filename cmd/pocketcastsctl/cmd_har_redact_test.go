package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestHARRedactFlagsDoNotOverwriteFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("in.har", []byte(`{"log":{"entries":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flag     string
		wantCode int
	}{
		{"--help", 0},
		{"-h", 0},
		{"--unknown", 2},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			const original = "keep this file"
			if err := os.WriteFile(tc.flag, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := runForTest(t, []string{"har", "redact", "in.har", tc.flag}, "")
			if code != tc.wantCode || stdout != "" || !strings.Contains(stderr, "har redact <in.har> <out.har>") {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if got, err := os.ReadFile(tc.flag); err != nil || string(got) != original {
				t.Errorf("expected %q to remain unchanged, got %q, err=%v", tc.flag, got, err)
			}
		})
	}
}

func TestHARRedactHelpWithoutPaths(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"har", "redact", "--help"}, "")
	if code != 0 || stdout != "" || !strings.Contains(stderr, "har redact <in.har> <out.har>") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestHARRedactLiteralPathsAfterDoubleDash(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("-input.har", []byte(`{"log":{"entries":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runForTest(t, []string{"har", "redact", "--", "-input.har", "--help"}, "")
	if code != 0 || stdout != "wrote: --help\n" || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got, err := os.ReadFile("--help"); err != nil || !json.Valid(got) {
		t.Fatalf("expected JSON in literal --help file, got %q, err=%v", got, err)
	}
}
