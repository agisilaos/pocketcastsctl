package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/config"
)

// Simulate a user taking longer than every operation started before input.
// Operations started after input still get their real deadline.
func (cli *invocation) expireQueueOperationsOnInput(t *testing.T) func() {
	t.Helper()
	start := cli.queueOperationContext
	var pending []context.CancelFunc
	var answered, fresh bool
	t.Cleanup(func() {
		if !fresh {
			t.Error("expected a fresh queue deadline after user input")
		}
	})
	cli.queueOperationContext = func(parent context.Context) (context.Context, context.CancelFunc) {
		earliest := time.Now().Add(15 * time.Second)
		ctx, cancel := start(parent)
		if deadline, ok := ctx.Deadline(); !ok || deadline.Before(earliest) || deadline.After(time.Now().Add(15*time.Second)) {
			t.Errorf("expected a fresh 15-second queue deadline, got %v", deadline)
		}
		fresh = answered
		pending = append(pending, cancel)
		return ctx, cancel
	}
	return func() {
		for _, cancel := range pending {
			cancel()
		}
		answered = true
	}
}

func TestQueuePickAllowsTimeForHumanSelection(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	t.Setenv(config.EnvAccessToken, "test-token")
	cli.setupWebActionFakeOsa(t, `{"clicked":true,"clickedLabel":"Play"}`)
	picker := filepath.Join(t.TempDir(), "fzf")
	expire := cli.expireQueueOperationsOnInput(t)
	lookup := cli.lookPath
	cli.lookPath = func(name string) (string, error) {
		if name == "fzf" {
			expire()
			return picker, nil
		}
		return lookup(name)
	}
	if err := os.WriteFile(picker, []byte("#!/bin/sh\nprintf ' 1 Episode\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"episodes":[{"uuid":"a1111111-1111-1111-1111-111111111111","title":"Episode"}]}`))
	}))
	defer server.Close()
	writeSmokeConfig(t, server.URL)
	code, stdout, stderr := cli.withPickerTerminal().runForTest(t, []string{"web", "play"}, "")
	if code != 0 || stdout != "playing: Episode\n" || stderr != "" {
		t.Fatalf("selection after API timeout failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestQueueInteractiveCommandsRespectParentCancellation(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("cancelled command reached API: %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.APIBaseURL = server.URL
	t.Setenv(config.EnvAccessToken, "test-token")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, command := range []string{"web", "pick", "rm"} {
		t.Run(command, func(t *testing.T) {
			code, stdout, stderr := cli.runForTestWithRunner(t, nil, "", func(cli invocation, _ []string) int {
				if command == "pick" {
					return cli.withPickerTerminal().runPlay(nil, cfg, ctx)
				}
				return cli.runQueueRemove([]string{"--force", "a1111111-1111-1111-1111-111111111111"}, cfg, ctx, "0")
			})
			if code != 1 || stdout != "" || !strings.Contains(stderr, "context canceled") {
				t.Fatalf("parent cancellation lost: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if command == "pick" && !strings.Contains(stderr, "after 0 attempt(s): context canceled") {
				t.Errorf("expected zero queue attempts, got %q", stderr)
			}
		})
	}
}
