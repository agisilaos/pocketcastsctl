package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestLocalStatusMigratesLegacyStateAndKeepsJSONContract(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, configPath)
	statePath := config.StatePath()
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte(`{"pid":1234,"command":["mpv","https://secret.test/audio"]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runForTest(t, []string{"local", "status", "--json"}, "")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if payload["status"] != "stopped" {
		t.Fatalf("payload = %v, want stopped", payload)
	}
	if !strings.Contains(stderr, "discarded legacy local playback state") || strings.Contains(stderr, "secret.test") {
		t.Fatalf("stderr warning missing or leaked state: %q", stderr)
	}
	if _, err := os.Stat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy state still exists: %v", err)
	}
}

func TestLocalStatusRetainsIncompatibleState(t *testing.T) {
	for _, tc := range []struct {
		name, data string
	}{
		{"incomplete v2", `{"version":2,"process":{"pid":1,"birth_unix_micros":1}}`},
		{"future v3", `{"version":3,"process":{"pid":12,"birth_unix_micros":34},"player":"mpv","launched_at":"2025-01-01T00:00:00Z"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			statePath := config.StatePath()
			if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(statePath, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}

			code, stdout, stderr := runForTest(t, []string{"local", "status", "--json"}, "")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "incompatible local playback state") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			got, err := os.ReadFile(statePath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.data {
				t.Fatalf("incompatible state changed: %s", got)
			}
		})
	}
}

func TestLocalStatusPreservesCustomProfileFiles(t *testing.T) {
	for _, tc := range []struct{ name, profile string }{
		{"config named state.json", "state.json"},
		{"unrelated sibling", "config.json"},
		{"long profile filename", strings.Repeat("x", 240) + ".json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(config.EnvConfigPath, filepath.Join(dir, tc.profile))
			if code, _, stderr := runForTest(t, []string{"config", "init"}, ""); code != 0 {
				t.Fatalf("config init: exit %d, stderr %q", code, stderr)
			}
			// This can be the profile itself or another application's state.
			path := filepath.Join(dir, "state.json")
			if tc.profile != "state.json" {
				if err := os.WriteFile(path, []byte(`{"custom":123}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			code, stdout, stderr := runForTest(t, []string{"local", "status", "--json"}, "")
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(before) {
				t.Errorf("local status changed %s: got %q, err %v", path, after, err)
			}
			var status struct{ Status string }
			if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &status) != nil || status.Status != "stopped" {
				t.Errorf("expected a quiet stopped snapshot, got exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestLocalStatusPreservesProfileInDefaultStateSlot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvConfigPath, "")
	defaultProfile := config.Path()
	path := config.StatePath()
	t.Setenv(config.EnvConfigPath, path)
	if err := config.Init(false); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, defaultProfile)
	code, _, stderr := runForTest(t, []string{"local", "status"}, "")
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Fatalf("default status changed another profile: %v", err)
	}
	if code != 1 || !strings.Contains(stderr, "incompatible local playback state") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}
