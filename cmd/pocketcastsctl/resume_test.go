//go:build darwin || linux

package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
	"pocketcastsctl/internal/pocketcasts"
)

// A loopback-only queue, fake credential store, isolated HOME and empty PATH.
// No real credential lookup, browser or audio device is allowed.
func savedPositionFixture(t *testing.T, positions ...string) (invocation, string) {
	t.Helper()
	var bodies []string
	for _, fields := range positions {
		bodies = append(bodies, `{"episodes":[{"uuid":"`+continueA+`","podcast":"`+continueB+`","url":"https://example.invalid/synthetic","title":"Test","duration":1800`+fields+`}]}`)
	}
	return savedQueueFixture(t, bodies...)
}

func savedQueueFixture(t *testing.T, bodies ...string) (invocation, string) {
	t.Helper()
	cli := newInvocation("pc")
	cli.continueFixture(t, bodies...)
	t.Setenv(config.EnvAccessToken, "")
	base := os.Getenv(config.EnvAPIBaseURL)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(base+"\x00listener\x00webplayer")))
	store := cli.useCommandMemoryStore(t)
	store.credentials[key] = authn.Credentials{AccessToken: "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"listener"}`)) + ".y"}
	writeSavedConfigForTest(t, map[string]any{"api_base_url": base, "auth": config.AuthConfig{SessionKey: key, AccountID: "listener", Scope: authn.ScopeWebPlayer}})
	state := config.StatePath()
	hash := sha256.Sum256([]byte(strings.Join([]string{state, key, continueB, continueA}, "\x00")))
	dir := filepath.Join(filepath.Dir(state), fmt.Sprintf("progress-%x", hash))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "position")
	if err := os.WriteFile(path, []byte("975750 1800000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return cli, path
}

func TestPlaybackPositionResolution(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"only Mac", "", "16:15"}, {"same second", `,"playedUpTo":975.1`, "16:15"}, {"different", `,"playedUpTo":325`, "Pocket Casts 5:25"},
		{"reset", `,"playedUpTo":0`, ""}, {"completed", `,"playingStatus":3,"playedUpTo":325`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli, path := savedPositionFixture(t, tc.fields)
			code, out, diag := cli.runForTest(t, strings.Fields("play 1 --dry-run"), "")
			if code != 0 || diag != "" || !strings.Contains(out, tc.want) || tc.want == "" && strings.Contains(out, "[from") || tc.name == "same second" && strings.Contains(out, "Choose") {
				t.Fatal(code, out, diag)
			}
			code, out, diag = cli.runForTest(t, strings.Fields("play 1 --from-start --dry-run"), "")
			if code != 0 || strings.Contains(out, "16:15") || strings.Contains(out, "5:25") {
				t.Fatal(code, out, diag)
			}
			if tc.name == "only Mac" {
				code, out, diag = cli.runForTest(t, strings.Fields("continue --dry-run"), "")
				if code != 0 || !strings.Contains(out, "16:15") {
					t.Fatal(code, out, diag)
				}
				code, out, diag = cli.runForTest(t, strings.Fields("web continue --dry-run"), "")
				if code != 1 || strings.Contains(out+diag, "16:15") {
					t.Fatal(code, out, diag)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			code, out, diag = cli.runForTest(t, strings.Fields("play 1 --dry-run"), "")
			if code != 0 || tc.name == "different" && !strings.Contains(out, "5:25") {
				t.Fatal(code, out, diag)
			}
		})
	}
}

func TestPlaybackConflictPreservesPlayer(t *testing.T) {
	cli, path := savedPositionFixture(t, `,"playedUpTo":325`)
	code, output := cli.terminalCommand(t, 90, "1\n\n", "play")
	if code != 0 || !strings.Contains(output, "[1] This Mac") || !strings.Contains(output, "[2] Pocket Casts") {
		t.Fatalf("canceling after picking a conflicting episode: %d %q", code, output)
	}
	for _, args := range []string{"play 1", "continue"} {
		code, out, diag := cli.runForTest(t, strings.Fields(args), "1\n")
		if code != 2 || out != "" || !strings.Contains(diag, "16:15") || !strings.Contains(diag, "5:25") || !strings.Contains(diag, "Playback unchanged") {
			t.Fatal(args, code, out, diag)
		}
	}
	for _, tc := range []struct {
		input string
		code  int
		want  string
	}{{"\n", 0, "Enter to cancel"}, {"3\n", 2, "unchanged"}, {"1\n", 1, "continuing from 16:15"}, {"2\n", 1, "continuing from 5:25"}} {
		code, out := cli.terminalCommand(t, 90, tc.input, "play", "1")
		if code != tc.code || !strings.Contains(out, tc.want) || !strings.Contains(out, "[1] This Mac") || !strings.Contains(out, "[2] Pocket Casts") {
			t.Fatal(tc.input, code, out)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "975750 1800000\n" {
		t.Fatal("bookmark changed")
	}
	if _, err := os.Stat(config.StatePath()); !os.IsNotExist(err) {
		t.Fatal("player state changed")
	}
}

func TestPlaybackChoiceRechecksFullPrecision(t *testing.T) {
	cli, _ := savedPositionFixture(t, `,"playedUpTo":325.1`, `,"playedUpTo":325.2`)
	code, out := cli.terminalCommand(t, 90, "2\n", "continue")
	if code != 2 || !strings.Contains(out, "positions changed") {
		t.Fatal(code, out)
	}
}

func TestDamagedProgressStaysWithOneEpisode(t *testing.T) {
	const second = `},{"uuid":"` + continueB + `","podcast":"` + continueA + `","title":"Other","url":"https://example.invalid/other","playedUpTo":62`
	for _, tc := range []struct{ name, fields string }{{"bookmark", ""}, {"metadata", `,"playedUpTo":25,"played_up_to":40`}} {
		t.Run(tc.name, func(t *testing.T) {
			cli, path := savedPositionFixture(t, tc.fields+second)
			if tc.name == "bookmark" {
				if err := os.WriteFile(path, []byte("malformed"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			code, out, diag := cli.runForTest(t, strings.Fields("play 2 --dry-run"), "")
			if code != 0 || !strings.Contains(out, "1:02") {
				t.Error(code, out, diag)
			}
			code, out, diag = cli.runForTest(t, strings.Fields("play 1 --dry-run"), "")
			if code != 1 || out != "" {
				t.Error(code, out, diag)
			}
			code, out, diag = cli.withPickerTerminal().runForTest(t, strings.Fields("play --search Other"), "2\n")
			if code != 1 || !strings.Contains(diag, "continuing from 1:02") {
				t.Error(code, out, diag)
			}
			if tc.name == "bookmark" {
				code, out, diag = cli.runForTest(t, strings.Fields("continue --dry-run"), "")
				if code != 0 || !strings.Contains(out, "1:02") || !strings.Contains(out, "unavailable") {
					t.Error(code, out, diag)
				}
				code, out, diag = cli.runForTest(t, []string{"continue"}, "")
				if code != 2 || !strings.Contains(diag, "unavailable") {
					t.Error("must not silently start the other episode", code, out, diag)
				}
			}
		})
	}
}

func TestRestartPlanKeepsOnlyBookmarkDestination(t *testing.T) {
	for _, fields := range []string{`,"playedUpTo":123`, `,"playedUpTo":"bad"`} {
		cli, path := savedPositionFixture(t, fields)
		if err := os.WriteFile(path, []byte("malformed"), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		snapshot, scope, ok := cli.loadLocalPlaybackQueue(cfg, "play")
		if !ok || scope == "" {
			t.Fatal("expected a bound queue")
		}
		plans, err := localPlans(snapshot, planOptions{scope: scope, onlyID: continueA, fromStart: true})
		if err != nil {
			t.Fatal(err)
		}
		want := resumePlan{fromStart: true, bookmark: localplayback.BookmarkFor(config.StatePath(), scope, continueB, continueA)}
		if plans[continueA] != want {
			t.Errorf("%s: restart should retain the destination without resume data", fields)
		}
		code, out, diag := cli.runForTest(t, strings.Fields("play 1 --from-start --dry-run"), "")
		if code != 0 || diag != "" || out != "dry-run: would play local audio: Test ("+continueA+")\n" {
			t.Fatal(code, out, diag)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "malformed" {
			t.Fatal("bookmark changed")
		}
	}
}

func TestRestartChecksDuplicateIdentity(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	snapshot := pocketcasts.UpNextSnapshot{Episodes: []pocketcasts.UpNextEpisode{
		{UUID: continueA, Podcast: continueB},
		{UUID: continueA, Podcast: continueA},
	}}
	_, err := buildPlans(snapshot, nil, planOptions{scope: "listener", onlyID: continueA, fromStart: true})
	if err == nil || !strings.Contains(err.Error(), "inconsistent episode identity") {
		t.Fatalf("expected conflicting bookmark destinations, got %v", err)
	}
}

func TestLocalPickerPlansOnlyMatchingIDs(t *testing.T) {
	const body = `{"episodes":[
		{"uuid":"` + continueA + `","podcast":"` + continueB + `","title":"First"},
		{"uuid":"` + continueB + `","podcast":"` + continueA + `","title":"Other κόσμος","playedUpTo":62}
	]}`
	cli, _ := savedQueueFixture(t, body)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	queue, scope, ok := cli.loadLocalPlaybackQueue(cfg, "play")
	if !ok || scope == "" {
		t.Fatal("expected a bound queue")
	}
	for _, tc := range []struct {
		search string
		want   int
	}{{"missing", 0}, {"other", 1}, {"οσ", 1}, {"", 2}, {"  ", 2}} {
		t.Run(tc.search, func(t *testing.T) {
			rows, plans, err := localPickerPlans(queue, tc.search, planOptions{scope: scope})
			if err != nil || len(rows) != tc.want || len(plans) != tc.want {
				t.Fatalf("rows=%d plans=%d want %d each, err=%v", len(rows), len(plans), tc.want, err)
			}
			if tc.want == 1 && (rows[0].QueueIndex != 1 || plans[continueB].start != 62) {
				t.Fatal("lost original position or offset")
			}
		})
	}
}

func TestLocalPickerChecksHiddenOccurrences(t *testing.T) {
	body := `{"episodes":[
		{"uuid":"` + continueA + `","podcast":"` + continueB + `","title":"Hidden"},
		{"uuid":"` + strings.ToUpper(continueA) + `","podcast":"` + continueA + `","title":"Visible"}
	]}`
	cli, _ := savedQueueFixture(t, body)
	for _, tc := range []struct{ command, want, hidden string }{
		{"play --search Visible", "2. Visible · Progress unavailable", "Hidden"},
		{"play --search Hidden", "1. Hidden · Progress unavailable", "Visible"},
		{"play --search Visible --from-start", "2. Visible · Progress unavailable", "Hidden"},
	} {
		code, out, diag := cli.withPickerTerminal().runForTest(t, strings.Fields(tc.command), "\n")
		if code != 0 || out != "" || !strings.Contains(diag, tc.want) || strings.Contains(diag, tc.hidden) {
			t.Errorf("%s: %d %q %q", tc.command, code, out, diag)
		}
	}
}

func TestLocalPickerMissStillRejectsInvalidSync(t *testing.T) {
	cli, _ := savedQueueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"First"}],"episodeSync":{}}`)
	code, out, diag := cli.withPickerTerminal().runForTest(t, []string{"play", "--search", "missing"}, "\n")
	if code != 1 || out != "" || diag != "play: unknown Up Next response shape\n" {
		t.Fatal(code, out, diag)
	}
}
