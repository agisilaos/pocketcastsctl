package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlainStatusKeepsTitlesInOneField(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"One\r\nTwo\tThree","url":"https://example.invalid/a"}]}`)
	cli.startSilentPlayer(t)
	for _, tc := range []struct {
		command string
		keys    []string
	}{
		{"local status --plain", []string{"title"}},
		{"now --plain", []string{"local_title", "queue_next_title"}},
	} {
		code, out, err := cli.runForTest(t, strings.Fields(tc.command), "")
		for _, key := range tc.keys {
			if code != 0 || !strings.Contains(out, "\n"+key+"\tOne Two Three\n") {
				t.Errorf("%s: %d %q %q", key, code, out, err)
			}
		}
	}
}

func TestLocalStatusPlainShortWrite(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, continueOne)
	cli.startSilentPlayer(t)
	checkShortWrite(t, cli, []string{"local", "status", "--plain"}, "status\tplaying\ntitle\t")
}

func (cli invocation) startSilentPlayer(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "mpv"), []byte("#!/bin/sh\nexec /bin/sleep 8\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if code, _, err := cli.runForTest(t, []string{"local", "play", "1"}, ""); code != 0 {
		t.Fatalf("start: %d %q", code, err)
	}
	t.Cleanup(func() { cli.runForTest(t, []string{"local", "stop"}, "") })
}
