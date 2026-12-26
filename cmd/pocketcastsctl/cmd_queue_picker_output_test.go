package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestQueuePickNoPlayPrintsOnlySelectedUUID(t *testing.T) {
	t.Setenv(config.EnvAccessToken, "test-token")
	installFakeFZF(t, "#!/bin/sh\nexit 2\n")
	const uuid = "a1111111-1111-1111-1111-111111111111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[{"uuid":"` + uuid + `","title":"Choose this episode"}]}`))
	}))
	defer server.Close()
	writeSmokeConfig(t, server.URL)
	code, stdout, stderr := runForTest(t, []string{"queue", "api", "pick", "--no-play"}, "1\n")
	if code != 0 || stdout != uuid+"\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q; stdout must contain only selected UUID", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "1. Choose this episode") || !strings.Contains(stderr, "Pick number") {
		t.Fatalf("picker menu and prompt missing from stderr: %q", stderr)
	}
}

func TestQueuePickKeepsMultilineTitleOnOneRow(t *testing.T) {
	const first = "a1111111-1111-1111-1111-111111111111"
	const second = "b2222222-2222-2222-2222-222222222222"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[
			{"uuid":"` + first + `","title":"Part One\n2 Sequel"},
			{"uuid":"` + second + `","title":"Second"}
		]}`))
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(config.EnvAccessToken, "test-token")
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	writeSmokeConfig(t, server.URL)
	args := []string{"queue", "api", "pick", "--no-play"}

	t.Run("fzf", func(t *testing.T) {
		// Select the line containing the only occurrence of Sequel, like fzf --filter.
		installFakeFZF(t, "#!/bin/sh\nexec /usr/bin/grep -F Sequel\n")
		code, stdout, stderr := runForTest(t, args, "")
		if code != 0 || stdout != first+"\n" || stderr != "" {
			t.Fatalf("Sequel belongs to episode 1, got code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("numbered prompt", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		code, stdout, stderr := runForTest(t, args, "2\n")
		if code != 0 || stdout != second+"\n" || !strings.Contains(stderr, "1. Part One 2 Sequel  (a1111111)\n 2. Second  (b2222222)") {
			t.Fatalf("want two single-line choices and episode 2, got code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
}
