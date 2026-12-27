package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"pocketcastsctl/internal/browsercontrol"
)

func TestCLICommandPreservesLocalInvocation(t *testing.T) {
	cli := newInvocation("./pocketcastsctl")
	if got := cli.cliCommand("doctor --quick"); got != "./pocketcastsctl doctor --quick" {
		t.Fatalf("cliCommand() = %q", got)
	}

}

func TestBrowserAutomationFailureExplainsRecovery(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	previous := cli.applicationAvailable
	cli.applicationAvailable = func(appName string) bool { return appName == "Safari" }
	t.Cleanup(func() { cli.applicationAvailable = previous })

	tests := []struct {
		name        string
		err         error
		browser     string
		wantMessage string
		wantHint    string
	}{
		{
			name:        "missing Chrome",
			err:         errors.New(`browser application "Google Chrome" is not installed`),
			browser:     "chrome",
			wantMessage: `browser application "Google Chrome" is not installed`,
			wantHint:    "config set browser safari",
		},
		{
			name:        "Safari JavaScript permission",
			err:         errors.New(`Found 1 matching tab(s) but JavaScript execution failed: You must enable 'Allow JavaScript from Apple Events'`),
			browser:     "safari",
			wantMessage: "Safari blocked Web Player automation",
			wantHint:    "Safari Settings > Developer",
		},
		{
			name:        "unstructured missing tab",
			err:         errors.New("browser reported no tab found"),
			browser:     "chrome",
			wantMessage: "no Pocket Casts Web Player tab",
			wantHint:    "web login --browser chrome",
		},
		{
			name:        "missing tab",
			err:         errors.New("after 3 attempt(s): No tab found in Safari with URL containing: pocketcasts.com"),
			browser:     "safari",
			wantMessage: "no Pocket Casts Web Player tab",
			wantHint:    "web login --browser safari",
		},
		{
			name:        "incompatible Dia",
			err:         errors.New("Dia got an error: Can’t make |tabs| of item 1 of every window into type specifier. (-1700)"),
			browser:     "dia",
			wantMessage: "Dia does not expose a compatible tab automation interface",
			wantHint:    "config set browser safari",
		},
		{
			name:        "Dia syntax failure",
			err:         errors.New("501:511: syntax error: A property can't go after this identifier. (-2740)"),
			browser:     "dia",
			wantMessage: "could not start automation for Dia",
			wantHint:    "doctor --quick",
		},
		{
			name:        "Dia missing JavaScript launch flag",
			err:         errors.New("JavaScript execution via AppleScript requires the --enable-applescript-javascript launch flag. (-10006)"),
			browser:     "dia",
			wantMessage: "Dia is running without AppleScript JavaScript support",
			wantHint:    "web login --browser dia",
		},
		{
			name:        "Dia ignored playback action",
			err:         &browsercontrol.ActionNotAppliedError{Application: "Dia", Label: "Play", State: browsercontrol.PlaybackStatePaused},
			browser:     "dia",
			wantMessage: "Dia did not apply the Web Player playback action",
			wantHint:    "config set browser safari",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := cli.newBrowserTarget(tt.browser, "", "pocketcasts.com")
			message, hint := target.failure(tt.err)
			if !strings.Contains(message, tt.wantMessage) {
				t.Fatalf("message = %q, want substring %q", message, tt.wantMessage)
			}
			if !strings.Contains(hint, tt.wantHint) {
				t.Fatalf("hint = %q, want substring %q", hint, tt.wantHint)
			}
		})
	}
}

func TestBrowserLaunchArgumentsEnableDiaJavaScript(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	previous := cli.inspectDiaProcess
	t.Cleanup(func() { cli.inspectDiaProcess = previous })

	cli.inspectDiaProcess = func(string) diaProcessState { return diaNotRunning }
	target := cli.newBrowserTarget("dia", "", "pocketcasts.com")
	args, err := target.launchArguments()
	if err != nil {
		t.Fatalf("launchArguments() error: %v", err)
	}
	if len(args) != 1 || args[0] != diaJavaScriptLaunchFlag {
		t.Fatalf("launch args = %#v", args)
	}

	cli.inspectDiaProcess = func(string) diaProcessState {
		return diaJavaScriptDisabled
	}
	_, err = cli.newBrowserTarget("dia", "", "pocketcasts.com").launchArguments()
	if err == nil || !strings.Contains(err.Error(), diaJavaScriptLaunchFlag) {
		t.Fatalf("running Dia error = %v", err)
	}
}

func TestDiaBrowserAppOverrideKeepsDiaLaunchHandling(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	previous := cli.inspectDiaProcess
	t.Cleanup(func() { cli.inspectDiaProcess = previous })

	inspectedApp := ""
	cli.inspectDiaProcess = func(appName string) diaProcessState {
		inspectedApp = appName
		return diaNotRunning
	}
	target := cli.newBrowserTarget("dia", "Dia Beta", "pocketcasts.com")
	args, err := target.launchArguments()
	if err != nil {
		t.Fatalf("launchArguments() error: %v", err)
	}
	if inspectedApp != "Dia Beta" {
		t.Fatalf("inspected app = %q, want Dia Beta", inspectedApp)
	}
	if len(args) != 1 || args[0] != diaJavaScriptLaunchFlag {
		t.Fatalf("launch args = %#v", args)
	}
}

func TestRunWebLoginHumanizesDiaLaunchFlagError(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	previousAvailable := cli.applicationAvailable
	previousInspect := cli.inspectDiaProcess
	cli.applicationAvailable = func(string) bool { return true }
	cli.inspectDiaProcess = func(string) diaProcessState {
		return diaJavaScriptDisabled
	}
	t.Cleanup(func() {
		cli.applicationAvailable = previousAvailable
		cli.inspectDiaProcess = previousInspect
	})

	code, _, stderr := cli.runForTest(t, []string{"web", "login", "--browser", "dia"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"web login failed: Dia is running without AppleScript JavaScript support",
		"quit Dia, then run `pocketcastsctl web login --browser dia`",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr missing %q: %q", want, stderr)
		}
	}
}

type nativeTabMiss struct{ error }

func (nativeTabMiss) TabMissing() bool { return true }

func TestMissingTabRecoveryIgnoresFilterText(t *testing.T) {
	cli := newInvocation("pc")
	cli.applicationAvailable = func(string) bool { return true }
	for _, tc := range []struct {
		name, filter string
		err          error
	}{
		{"wrapped native", "--enable-applescript-javascript", fmt.Errorf("after 3 attempt(s): %w", nativeTabMiss{errors.New("missing: --enable-applescript-javascript")})},
		{"script", "is not installed", errors.New("after 3 attempt(s): 7:11: execution error: No tab found in Google Chrome with URL containing: is not installed (-2700)")},
		{"dashboard", "Allow JavaScript from Apple Events", errors.New("No tab found in Google Chrome with URL containing: Allow JavaScript from Apple Events")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message, hint := cli.newBrowserTarget("chrome", "", tc.filter).failure(tc.err)
			want := fmt.Sprintf("no Pocket Casts Web Player tab matching %q was found in Google Chrome", tc.filter)
			if message != want || !strings.Contains(hint, "web login --browser chrome") {
				t.Errorf("message %q, hint %q", message, hint)
			}
		})
	}
}

func TestMissingApplicationNameResemblingTabMiss(t *testing.T) {
	cli := newInvocation("pc")
	cli.applicationAvailable = func(name string) bool { return name == "Safari" }
	for _, name := range []string{"Beta: No tab found", "No tab found in Chrome with URL containing: x"} {
		target := cli.newBrowserTarget("chrome", name, "anything")
		message, hint := target.failure(target.applicationError())
		if !strings.Contains(message, "is not installed") || !strings.Contains(hint, "config set browser safari") {
			t.Errorf("app %q: message %q, hint %q", name, message, hint)
		}
	}
}

func TestMissingTabHintKeepsBrowserTarget(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	for _, tc := range []struct{ browser, override, want string }{
		{"Google-Chrome", "", "web login --browser chrome"},
		{"Vivaldi Beta", "", `web login --browser "Vivaldi Beta"`},
		{"google_chrome", "Chrome Beta", `web login --browser chrome --browser-app "Chrome Beta"`},
		{"chromium", "Test Browser", `web login --browser chromium --browser-app "Test Browser"`},
		{"My $Browser", "", "same browser and application"},
		{"chrome", "Beta $(test)", "same browser and application"},
	} {
		t.Run(tc.browser+tc.override, func(t *testing.T) {
			_, hint := cli.newBrowserTarget(tc.browser, tc.override, "").failure(errors.New("no tab found"))
			if !strings.Contains(hint, tc.want) || strings.Contains(hint, "$") {
				t.Errorf("hint %q, want %q", hint, tc.want)
			}
		})
	}
}

func TestDiaRecoveryKeepsSelectedApp(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cli.isolateBrowserSettings(t)
	cli.applicationAvailable = func(string) bool { return true }
	previous := cli.inspectDiaProcess
	t.Cleanup(func() { cli.inspectDiaProcess = previous })
	running := true
	cli.inspectDiaProcess = func(string) diaProcessState {
		if running {
			return diaJavaScriptDisabled
		}
		return diaNotRunning
	}
	cli.openWebLoginBrowser = func(string, string, ...string) error { t.Fatal("unexpected browser launch"); return nil }

	const login = `pocketcastsctl web login --browser dia --browser-app "Dia Beta"`
	code, _, stderr := cli.runForTest(t, []string{"web", "login", "--browser", "dia", "--browser-app", "Dia Beta"}, "")
	if code != 1 || !strings.Contains(stderr, login) || !strings.Contains(stderr, "quit") {
		t.Errorf("web login: %d %q", code, stderr)
	}

	writeSavedConfigForTest(t, map[string]any{"browser": "dia", "browser_app": "Dia Beta"})
	for _, active := range []bool{true, false} {
		running = active
		_, out, _ := cli.runForTest(t, []string{"doctor", "--quick", "--fix"}, "")
		if strings.Count(out, login) != 2 || strings.Contains(out, "web login --browser dia`") {
			t.Errorf("doctor running=%v: %s", running, out)
		}
	}

	running = true
	const unsafe = "Dia $(test)"
	code, _, stderr = cli.runForTest(t, []string{"web", "login", "--browser", "dia", "--browser-app", unsafe}, "")
	if code != 1 || strings.Contains(stderr, "$") || !strings.Contains(stderr, "web login with the same browser and application") {
		t.Errorf("unsafe login suggestion: %d %q", code, stderr)
	}
	writeSavedConfigForTest(t, map[string]any{"browser": "dia", "browser_app": unsafe})
	_, out, _ := cli.runForTest(t, []string{"doctor", "--quick", "--fix"}, "")
	if strings.Contains(out, "web login --browser") || !strings.Contains(out, "web login with the same browser and application") {
		t.Errorf("unsafe doctor suggestion: %s", out)
	}
}

func TestDiaInspectionFailureDoesNotAuthorizeLaunch(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.isolateBrowserSettings(t)
	cli.applicationAvailable = func(string) bool { return true }
	cli.inspectDiaProcess = func(string) diaProcessState { return diaUnknown }
	opened := false
	cli.openWebLoginBrowser = func(string, string, ...string) error { opened = true; return nil }
	code, _, stderr := cli.runForTest(t, []string{"web", "login", "--browser", "dia"}, "")
	if opened || code != 1 || !strings.Contains(stderr, "inspect Dia") {
		t.Fatalf("launch=%v, exit=%d, stderr=%q", opened, code, stderr)
	}
}
