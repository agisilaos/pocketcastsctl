package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestLocalLifecycleArgumentsNeverActOnHelpOrInvalidInput(t *testing.T) {
	for _, action := range []string{"pause", "resume", "stop"} {
		for _, argument := range []string{"--help", "-h", "--unknown", "extra"} {
			t.Run(action+"/"+argument, func(t *testing.T) {
				t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
				original := []byte(`{"pid":1234}`)
				if err := os.MkdirAll(filepath.Dir(config.StatePath()), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(config.StatePath(), original, 0o600); err != nil {
					t.Fatal(err)
				}
				code, stdout, stderr := runForTest(t, []string{action, argument}, "")
				wantCode := 2
				if argument == "--help" || argument == "-h" {
					wantCode = 0
				}
				if code != wantCode || !strings.Contains(strings.ToLower(stdout+stderr), "usage") {
					t.Errorf("code=%d stdout=%q stderr=%q, want usage with exit %d", code, stdout, stderr, wantCode)
				}
				got, err := os.ReadFile(config.StatePath())
				if err != nil || string(got) != string(original) {
					t.Errorf("help/invalid arguments changed playback state: got=%s err=%v", got, err)
				}
			})
		}
	}
}

func TestLocalPickRejectsExtraArgumentsBeforeFetchingOrPlaying(t *testing.T) {
	for _, args := range [][]string{
		{"play", "1", "extra"},
		{"play", "--search", "One", "extra", "--from-start"},
		{"play", "--", "unexpected", "extra"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			cli := newInvocation("pocketcastsctl")
			requests := cli.continueFixture(t, continueOne)
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			marker := filepath.Join(dir, "started")
			t.Setenv("PLAYER_MARKER", marker)
			if err := os.WriteFile(filepath.Join(dir, "mpv"), []byte("#!/bin/sh\necho started > \"$PLAYER_MARKER\"\n"), 0o700); err != nil {
				t.Fatal(err)
			}

			// A scripted selection must never turn invalid arguments into playback.
			code, stdout, stderr := cli.runForTest(t, args, "1\n")
			if code != 2 || stdout != "" || !strings.Contains(stderr, "usage: pocketcastsctl play ") && !strings.Contains(stderr, "either --search") {
				t.Errorf("want usage error, got code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if requests.Load() != 0 || strings.Contains(stderr, "Enter to cancel") {
				t.Errorf("invalid input reached the picker: requests=%d stderr=%q", requests.Load(), stderr)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("expected no player launch, marker stat error=%v", err)
			}
		})
	}
}

func TestLocalPreviewRejectsMissingAudio(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"No audio"}]}`)
	for _, args := range []string{"play --dry-run 1", "play 1 --dry-run"} {
		code, out, diag := cli.runForTest(t, strings.Fields(args), "")
		if code != 1 || out != "" || !strings.Contains(diag, "No audio") || !strings.Contains(diag, "Web Player") {
			t.Errorf("%s: %d %q %q", args, code, out, diag)
		}
	}
}
