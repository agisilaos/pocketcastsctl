package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func (cli *invocation) isolateBrowserSettings(t *testing.T) {
	t.Helper()
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(config.EnvBrowser, "")
	t.Setenv(config.EnvBrowserApp, "")
	t.Setenv(config.EnvURLContains, "")
	t.Setenv(config.EnvAccessToken, "fixture")
	available, open := cli.applicationAvailable, cli.openWebLoginBrowser
	t.Cleanup(func() { cli.applicationAvailable, cli.openWebLoginBrowser = available, open })
}

func TestBrowserResolutionConfigSet(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, tc := range []struct {
		input, canonical, app string
		bestEffort            bool
	}{
		{"chrome", "chrome", "Google Chrome", false},
		{"Google Chrome", "chrome", "Google Chrome", false},
		{"googlechrome", "chrome", "Google Chrome", false},
		{"GOOGLE-Chrome", "chrome", "Google Chrome", false},
		{"google_chrome", "chrome", "Google Chrome", false},
		{"Safari", "safari", "Safari", false},
		{"Dia", "dia", "Dia", false},
		{"Arc", "arc", "Arc", true},
		{"Brave Browser", "brave", "Brave Browser", true},
		{"Microsoft_Edge", "edge", "Microsoft Edge", true},
		{"My-Browser Beta", "My-Browser Beta", "My-Browser Beta", true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			cli.isolateBrowserSettings(t)
			writeSavedConfigForTest(t, map[string]any{"browser_app": "Old App", "other": "keep"})
			var checked string
			cli.applicationAvailable = func(app string) bool { checked = app; return true }
			code, out, stderr := cli.runForTest(t, []string{"config", "set", "browser", tc.input}, "")
			doc := readSavedConfigForTest(t)
			if code != 0 || checked != tc.app || doc["browser"] != tc.canonical || doc["browser_app"] != "" || doc["other"] != "keep" ||
				!strings.Contains(out, "browser: "+tc.canonical+"\n") || strings.Contains(stderr, "best effort") != tc.bestEffort {
				t.Fatalf("exit=%d checked=%q saved=%v out=%q err=%q", code, checked, doc, out, stderr)
			}
		})
	}
}

func TestBrowserResolutionLogin(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, tc := range []struct {
		name                 string
		flags                []string
		app, saved, override string
	}{
		{"alias", []string{"--browser", "Google-Chrome"}, "Google Chrome", "chrome", ""},
		{"override", []string{"--browser", "google_chrome", "--browser-app", "Chrome Beta"}, "Chrome Beta", "chrome", "Chrome Beta"},
		{"known override", []string{"--browser", "chromium", "--browser-app", "Safari"}, "Safari", "chromium", "Safari"},
		{"custom", []string{"--browser", "Browser-X Beta"}, "Browser-X Beta", "Browser-X Beta", ""},
		{"chromium", []string{"--browser", "Chromium", "--browser-app", "My Browser"}, "My Browser", "chromium", "My Browser"},
		{"legacy", nil, "Google Chrome", "google-chrome", ""},
		{"app only", []string{"--browser-app", "Chrome Dev"}, "Chrome Dev", "google-chrome", "Chrome Dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli.isolateBrowserSettings(t)
			writeSavedConfigForTest(t, map[string]any{"browser": "google-chrome", "browser_app": ""})
			var checked, opened string
			cli.applicationAvailable = func(app string) bool { checked = app; return true }
			cli.openWebLoginBrowser = func(app, url string, args ...string) error { opened = app; return nil }
			code, out, stderr := cli.runForTest(t, append([]string{"web", "login"}, tc.flags...), "")
			doc := readSavedConfigForTest(t)
			if code != 0 || checked != tc.app || opened != tc.app || doc["browser"] != tc.saved || doc["browser_app"] != tc.override {
				t.Fatalf("exit=%d checked=%q opened=%q saved=%v out=%q err=%q", code, checked, opened, doc, out, stderr)
			}
		})
	}
}

func TestBrowserResolutionChromiumRequiresApp(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, args := range [][]string{{"web", "login", "--browser", "chromium"}, {"config", "set", "browser", "chromium"}} {
		t.Run(args[0], func(t *testing.T) {
			cli.isolateBrowserSettings(t)
			checked, opened := false, false
			cli.applicationAvailable = func(string) bool { checked = true; return true }
			cli.openWebLoginBrowser = func(string, string, ...string) error { opened = true; return nil }
			code, out, stderr := cli.runForTest(t, args, "")
			_, err := os.Stat(config.Path())
			if code != 2 || checked || opened || !os.IsNotExist(err) || !strings.Contains(stderr, "requires --browser-app") {
				t.Fatalf("exit=%d checked=%v opened=%v stat=%v out=%q err=%q", code, checked, opened, err, out, stderr)
			}
		})
	}
}

func TestBrowserResolutionLegacyDoctor(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.isolateBrowserSettings(t)
	writeSavedConfigForTest(t, map[string]any{"browser": "google_chrome"})
	before, err := os.ReadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	cli.applicationAvailable = func(app string) bool { return app == "Google Chrome" }
	code, out, stderr := cli.runForTest(t, []string{"doctor", "--quick", "--plain"}, "")
	after, err := os.ReadFile(config.Path())
	if err != nil || string(before) != string(after) || !strings.Contains(out, "Google Chrome installed") || !strings.Contains(out, `browser="chrome"`) {
		t.Fatalf("exit=%d config=%q out=%q err=%q", code, after, out, stderr)
	}
}

func TestBrowserResolutionQueue(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.isolateBrowserSettings(t)
	cli.setupWebActionFakeOsa(t, `[{"title":"Test","href":"h"}]`)
	cli.applicationAvailable = func(app string) bool { return app == "Microsoft Edge" }
	code, out, stderr := cli.runForTest(t, []string{"queue", "ls", "--browser", "Microsoft-Edge", "--plain"}, "")
	if code != 0 || out != "1\tTest\th\n" {
		t.Fatalf("exit=%d out=%q err=%q", code, out, stderr)
	}
}

func TestBrowserResolutionFallback(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	for input, want := range map[string]string{"": "Google Chrome", "custom-browser": "custom-browser"} {
		if got := cli.newBrowserTarget(input, "", "").AppName; got != want {
			t.Errorf("app for %q = %q, want %q", input, got, want)
		}
	}
}
