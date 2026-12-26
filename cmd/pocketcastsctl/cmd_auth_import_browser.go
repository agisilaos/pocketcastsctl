package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextretry"
)

type authImportBrowserOptions struct {
	browser     string
	profile     string
	force       bool
	noInput     bool
	outputMode  authOutputMode
	setupReader *bufio.Reader
}

func runAuthImportBrowser(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth import-browser", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	browser := fs.String("browser", "", "browser source: chrome, dia, or safari")
	profile := fs.String("profile", "", "browser profile directory name (for example, Profile 1)")
	force := fs.Bool("force", false, sessionReplacementForceHelp)
	noInput := fs.Bool("no-input", false, "disable prompts")
	var outputFlags authOutputFlags
	outputFlags.register(fs)
	if ok, code := parseFlagsOrExit(fs, args); !ok {
		return code
	}
	mode, code := outputFlags.resolveOrReport("auth import-browser")
	if code != 0 {
		return code
	}
	if fs.NArg() != 0 {
		return renderAuthCommandError("auth import-browser", "auth.usage", errors.New("usage: pocketcastsctl auth import-browser --browser <chrome|dia|safari> [--profile name] [--force] [--no-input] [--json|--plain]"), mode, 2)
	}
	code, _ = runAuthImportBrowserWithOptions(cfg, authImportBrowserOptions{
		browser:    *browser,
		profile:    *profile,
		force:      *force,
		noInput:    *noInput,
		outputMode: mode,
	})
	return code
}

// Both sign-in methods need the API and session store. Only offer a
// switch when the browser session itself is missing, unreadable or rejected.
func runAuthImportBrowserWithOptions(cfg config.Config, options authImportBrowserOptions) (exitCode int, browserFailure bool) {
	browserName := strings.ToLower(strings.TrimSpace(options.browser))
	if browserName == "" {
		return renderAuthCommandError("auth import-browser", "auth.input.browser_missing", errors.New("--browser is required (choose chrome, dia, or safari)"), options.outputMode, 2), false
	}
	if !authn.SupportedBrowser(browserName) {
		return renderAuthCommandError("auth import-browser", "auth.input.browser_unsupported", fmt.Errorf("unsupported browser %q (choose chrome, dia, or safari)", browserName), options.outputMode, 2), false
	}
	if browserName == "safari" && strings.TrimSpace(options.profile) != "" {
		return renderAuthCommandError("auth import-browser", "auth.input.profile_unsupported", errors.New("Safari does not support --profile; omit the flag"), options.outputMode, 2), false
	}
	if err := config.ValidateAuthUpdate(cfg.APIBaseURL); err != nil {
		return renderAuthCommandError("auth import-browser", "auth.session.persist_blocked", err, options.outputMode, 1), false
	}
	interactive := !options.noInput && options.outputMode == authOutputHuman && stdinIsTerminal()
	current, preflightErr := sessionReplacementPreflight(cfg)
	if preflightErr != nil {
		return renderSessionReplacementPreflightError("auth import-browser", preflightErr, options.outputMode), false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	api := authn.NewAPI(cfg.APIBaseURL, nil)
	candidates, warnings, err := authn.BrowserCandidates(ctx, browserReaderFactory(), browserName, options.profile, time.Now())
	if err != nil {
		return renderAuthCommandError("auth import-browser", "auth.browser.read_failed", err, options.outputMode, 1), true
	}
	valid, failures := authn.ValidBrowserCandidates(ctx, api, candidates)
	if len(valid) == 0 {
		for _, failure := range failures {
			status := upnextretry.Status(failure)
			if status != http.StatusUnauthorized && status != http.StatusForbidden {
				err := errors.New("could not verify the browser session with Pocket Casts. Check your network connection and retry")
				return renderAuthCommandError("auth import-browser", "auth.browser.verify_failed", err, options.outputMode, 1), false
			}
		}
		message := fmt.Sprintf("no valid Pocket Casts session found in %s", browserName)
		if len(failures) > 0 {
			message += fmt.Sprintf("; %s has a session, but Pocket Casts rejected it—sign in there again, then retry", authn.BrowserName(browserName))
		} else {
			message += "; " + authn.BrowserRecoveryHint(browserName, warnings)
		}
		return renderAuthCommandError("auth import-browser", "auth.browser.session_missing", errors.New(message), options.outputMode, 1), true
	}

	selected, err := selectBrowserCandidate(valid, interactive, options.setupReader)
	if err != nil {
		return renderAuthCommandError("auth import-browser", "auth.browser.profile_required", err, options.outputMode, 2), false
	}
	if err := confirmSessionReplacement(current, selected.Session, options.force, interactive); err != nil {
		return renderAuthCommandError("auth import-browser", "auth.account.replace_required", err, options.outputMode, 2), false
	}
	if _, err := installSession(ctx, cfg, api, selected.Session); err != nil {
		return renderAuthCommandError("auth import-browser", "auth.session.install_failed", err, options.outputMode, 1), false
	}
	return renderAuthSuccess("auth import-browser", selected.Session.Metadata(), selected.Browser, authn.BrowserProfileName(selected.Profile), options.outputMode), false
}

func selectBrowserCandidate(candidates []authn.BrowserCandidate, interactive bool, setupReader *bufio.Reader) (authn.BrowserCandidate, error) {
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if !interactive || !stdinIsTerminal() {
		profiles := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			profiles = append(profiles, authn.BrowserProfileName(candidate.Profile))
		}
		return authn.BrowserCandidate{}, fmt.Errorf("multiple signed-in profiles found (%s); rerun with --profile", strings.Join(profiles, ", "))
	}
	fmt.Fprintln(os.Stderr, "Multiple signed-in Pocket Casts profiles found:")
	for index, candidate := range candidates {
		fmt.Fprintf(os.Stderr, "  %d. %s\n", index+1, authn.BrowserProfileName(candidate.Profile))
	}
	reader := setupReader
	if reader == nil {
		reader = bufio.NewReader(os.Stdin)
	}
	for {
		fmt.Fprint(os.Stderr, "Choose a profile: ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return authn.BrowserCandidate{}, err
		}
		selected, err := strconv.Atoi(strings.TrimSpace(line))
		if err == nil && selected >= 1 && selected <= len(candidates) {
			return candidates[selected-1], nil
		}
		if setupReader == nil {
			return authn.BrowserCandidate{}, errors.New("invalid profile selection")
		}
		fmt.Fprintf(os.Stderr, "Choose a profile from 1 to %d.\n", len(candidates))
	}
}
