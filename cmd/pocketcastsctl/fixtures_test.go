package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestMain(m *testing.M) {
	// These helpers inherit a fixture profile, token and loopback endpoint from
	// their parent test. Ordinary test runs must start without caller settings.
	const remove = "POCKETCASTS_TEST_REMOVE_CONFIRMATION"
	const play = "POCKETCASTS_TEST_INTERRUPT_PLAY"
	if len(os.Args) == 2 && ((os.Args[1] == "-test.run=^TestQueueRemovalConfirmationProcess$" && os.Getenv(remove) == "1") ||
		(os.Args[1] == "-test.run=^TestLocalPlayInterruptWorker$" && os.Getenv(play) == "1")) {
		m.Run()
		return
	}
	for _, key := range []string{
		remove, play, config.EnvConfigPath, config.EnvAPIBaseURL, config.EnvAccessToken,
		config.EnvBrowser, config.EnvBrowserApp, config.EnvURLContains, "POCKETCASTS_UP_NEXT_CACHE",
	} {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	home, err := os.MkdirTemp("", "pocketcastsctl-tests-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)

	// A non-system osascript also rules out native Apple Events. Browser
	// fixtures prepend their own runner when they need a specific response.
	bridge := filepath.Join(home, "osascript")
	if err := os.WriteFile(bridge, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		panic(err)
	}
	for key, value := range map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": home, "XDG_CACHE_HOME": home,
		"PATH": home + string(os.PathListSeparator) + os.Getenv("PATH"),
	} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}
	if path, err := exec.LookPath("osascript"); err != nil || path != bridge {
		panic("failed to isolate browser automation")
	}
	m.Run()
}

func writeVerificationStatus(w http.ResponseWriter, status int) {
	if status == http.StatusServiceUnavailable {
		// Keep the 503 for guidance checks, with the next attempt beyond the verification deadline.
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(status)
}

func TestCommandFixturesIgnoreCallerSettings(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "caller.json")
	const sentinel = `{"browser":"chrome","caller":true}`
	if err := os.WriteFile(profile, []byte(sentinel), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, profile)
	state := config.StatePath()
	if err := os.MkdirAll(filepath.Dir(state), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte(`{"pid":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte("#!/bin/sh\n: > \"$CALLER_MARKER\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("fixture contacted caller endpoint: %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	marker := filepath.Join(dir, "called")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.v",
		"-test.run=^Test(RunAuthLoginRejectsTemporaryAPIBaseBeforeNetwork|NowJSONIncludesWebPlaybackSnapshot|CLISmokeCoreCommands|QueuePickNoPlayPrintsOnlySelectedUUID|CLISmokeQueueAPIPlayDryRun)$")
	cmd.Env = append(os.Environ(),
		"PATH="+dir, "CALLER_MARKER="+marker, "HTTPS_PROXY="+server.URL, "NO_PROXY=",
		config.EnvAPIBaseURL+"="+server.URL, config.EnvAccessToken+"=caller-token",
		"POCKETCASTS_TEST_REMOVE_CONFIRMATION=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil || bytes.Count(out, []byte("\n--- PASS: Test")) != 5 ||
		!bytes.Contains(out, []byte("--- PASS: TestCLISmokeCoreCommands/now_json ")) {
		t.Errorf("expected all five fixtures to pass: %v\n%s", err, out)
	}
	if data, err := os.ReadFile(profile); err != nil || string(data) != sentinel {
		t.Error("fixture replaced the caller profile")
	}
	if _, err := os.Stat(state); err != nil {
		t.Errorf("fixture removed caller playback state: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("fixture tried to control the caller browser")
	}
}
