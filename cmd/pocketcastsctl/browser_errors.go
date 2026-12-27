package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
)

const defaultWebPlayerURL = "https://pocketcasts.com/podcasts"
const diaJavaScriptLaunchFlag = "--enable-applescript-javascript"

type diaProcessState uint8

const (
	diaUnknown diaProcessState = iota
	diaNotRunning
	diaJavaScriptDisabled
	diaJavaScriptEnabled
)

type browserTarget struct {
	browserEnvironment
	browsercontrol.Target
	urlContains string
}

func (cli browserEnvironment) newBrowserTarget(browser, app, urlContains string) browserTarget {
	return browserTarget{
		browserEnvironment: cli,
		Target:             browsercontrol.ResolveBrowser(browser, app),
		urlContains:        strings.TrimSpace(urlContains),
	}
}

func macOSApplicationAvailable(appName string) bool {
	appName = strings.TrimSpace(appName)
	if appName == "" {
		return false
	}
	// Skip a Launch Services subprocess for known standard installations.
	// Keep its search behavior for alternate locations and custom app names.
	if runtime.GOOS == "darwin" && browsercontrol.IsStandardApp(appName) {
		executable := "/Applications/" + appName + ".app/Contents/MacOS/" + appName
		if info, err := os.Stat(executable); err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
			return true
		}
	}
	return exec.Command("/usr/bin/open", "-Ra", appName).Run() == nil
}

func detectDiaProcess(appName string) diaProcessState {
	output, err := exec.Command("/bin/ps", "-axo", "command=").Output()
	if err != nil {
		return diaUnknown
	}
	appName = strings.TrimSpace(appName)
	if appName == "" {
		appName = "Dia"
	}
	appBundleMarker := "/" + appName + ".app/Contents/MacOS/"
	state := diaNotRunning
	for _, command := range strings.Split(string(output), "\n") {
		if !strings.Contains(command, appBundleMarker) {
			continue
		}
		state = diaJavaScriptDisabled
		for _, arg := range strings.Fields(command) {
			if arg == diaJavaScriptLaunchFlag {
				return diaJavaScriptEnabled
			}
		}
	}
	return state
}

func (t browserTarget) isDia() bool {
	return t.Name == "dia" || strings.EqualFold(t.AppName, "Dia")
}

func (t browserTarget) launchArguments() ([]string, error) {
	if !t.isDia() {
		return nil, nil
	}
	switch t.inspectDiaProcess(t.AppName) {
	case diaJavaScriptDisabled:
		return nil, fmt.Errorf("Dia is running without %s", diaJavaScriptLaunchFlag)
	case diaNotRunning:
		return []string{diaJavaScriptLaunchFlag}, nil
	case diaJavaScriptEnabled:
		return nil, nil
	default:
		return nil, errors.New("could not inspect Dia launch settings")
	}
}

func (t browserTarget) applicationError() error {
	appName := t.AppName
	if t.applicationAvailable(appName) {
		return nil
	}
	return fmt.Errorf("browser application %q is not installed", appName)
}

func (cli browserEnvironment) browserFallback(excludeApp string) (string, bool) {
	for _, name := range []string{"safari", "chrome"} {
		candidate := browsercontrol.ResolveBrowser(name, "")
		if strings.EqualFold(candidate.AppName, strings.TrimSpace(excludeApp)) {
			continue
		}
		if cli.applicationAvailable(candidate.AppName) {
			return candidate.Name, true
		}
	}
	return "", false
}

func (t browserTarget) printFailure(stderr io.Writer, operation string, err error) {
	message, hint := t.failure(err)
	fmt.Fprintf(stderr, "%s failed: %s\n", operation, message)
	if hint != "" {
		fmt.Fprintln(stderr, "next:", hint)
	}
}

func (t browserTarget) failure(err error) (string, string) {
	appName := t.AppName
	var actionErr *browsercontrol.ActionNotAppliedError
	if errors.As(err, &actionErr) {
		if fallback, ok := t.browserFallback(appName); ok {
			return fmt.Sprintf("%s did not apply the Web Player playback action", appName),
				fmt.Sprintf("run `%s`", t.cliCommand("config set browser "+fallback))
		}
		return fmt.Sprintf("%s did not apply the Web Player playback action", appName),
			"use Safari or Chrome for Web Player playback actions"
	}

	raw := "browser automation failed"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		raw = strings.TrimSpace(err.Error())
	}
	lower := strings.ToLower(raw)
	// Script and dashboard errors lose the native type. Their URL filter
	// can contain arbitrary launch or permission diagnostics.
	var miss interface{ TabMissing() bool }
	tabMiss := "no tab found in " + strings.ToLower(appName) + " with url containing: "
	if (errors.As(err, &miss) && miss.TabMissing()) || strings.Contains(lower, tabMiss) {
		return t.missingTabFailure()
	}
	if strings.Contains(lower, diaJavaScriptLaunchFlag) {
		return "Dia is running without AppleScript JavaScript support",
			"quit Dia, then " + loginHint(t.loginCommand())
	}
	if strings.Contains(lower, "is not installed") || strings.Contains(lower, "unable to find application named") {
		if fallback, ok := t.browserFallback(appName); ok {
			return fmt.Sprintf("browser application %q is not installed", appName),
				fmt.Sprintf("run `%s`", t.cliCommand("config set browser "+fallback))
		}
		return fmt.Sprintf("browser application %q is not installed", appName), "install it or choose another browser with `--browser`"
	}

	if strings.Contains(lower, "allow javascript from apple events") || strings.Contains(lower, "javascript execution is not currently allowed") {
		if strings.EqualFold(appName, "Safari") {
			return "Safari blocked Web Player automation",
				"enable \"Allow JavaScript from Apple Events\" in Safari Settings > Developer, then retry"
		}
		return fmt.Sprintf("%s blocked Web Player automation", appName),
			"enable JavaScript from Apple Events in the browser, then retry"
	}

	if strings.Contains(lower, "no tab found") {
		return t.missingTabFailure()
	}

	if strings.Contains(lower, "can’t make |tabs|") || strings.Contains(lower, "can't make |tabs|") || strings.Contains(lower, "(-1700)") {
		if fallback, ok := t.browserFallback(appName); ok {
			return fmt.Sprintf("%s does not expose a compatible tab automation interface", appName),
				fmt.Sprintf("run `%s`", t.cliCommand("config set browser "+fallback))
		}
		return fmt.Sprintf("%s does not expose a compatible tab automation interface", appName), "choose another browser with `--browser`"
	}

	if strings.Contains(lower, "syntax error") || strings.Contains(lower, "expected end of line") {
		if !t.Dedicated {
			if fallback, ok := t.browserFallback(appName); ok {
				return fmt.Sprintf("%s does not expose a compatible automation interface", appName),
					fmt.Sprintf("run `%s`", t.cliCommand("config set browser "+fallback))
			}
		}
		return fmt.Sprintf("could not start automation for %s", appName),
			fmt.Sprintf("run `%s` to check the configured browser", t.cliCommand("doctor --quick"))
	}

	return raw, ""
}

func (t browserTarget) missingTabFailure() (string, string) {
	needle := t.urlContains
	if needle == "" {
		needle = "pocketcasts.com"
	}
	return fmt.Sprintf("no Pocket Casts Web Player tab matching %q was found in %s", needle, t.AppName), loginHint(t.loginCommand()) + " to open the Web Player and sign in"
}

func loginHint(command string) string {
	if command == "" {
		return "run web login with the same browser and application"
	}
	return fmt.Sprintf("run `%s`", command)
}

func (t browserTarget) loginCommand() string {
	defaultTarget := browsercontrol.ResolveBrowser(t.Name, "")
	name := t.Name
	if defaultTarget.AppName == name {
		name = strconv.Quote(name)
	}
	login := "web login --browser " + name
	if t.AppName != defaultTarget.AppName {
		login += " --browser-app " + strconv.Quote(t.AppName)
	}
	// Avoid suggesting shell expansions or Go escapes as literal app names.
	if strings.ContainsAny(login, "$`!\\") {
		return ""
	}
	return t.cliCommand(login)
}
