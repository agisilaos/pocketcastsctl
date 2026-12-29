package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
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

func (cli invocation) runAuthImportBrowser(args []string, cfg config.Config) int {
	fs := cli.commandFlags("auth import-browser")
	browser := fs.String("browser", "", "required import source (chrome, dia or safari). Leaves the playback browser unchanged")
	profile := fs.String("profile", "", "Chrome or Dia profile directory name, such as 'Profile 1'. Omit for Safari")
	force := fs.Bool("force", false, sessionReplacementForceHelp)
	noInput := fs.Bool("no-input", false, "disable prompts. Use --profile when multiple valid profiles are available")
	mode, ok, code := cli.parseAuthFlags(fs, args)
	if !ok {
		return code
	}
	outcome := cli.runAuthImportBrowserWithOptions(cfg, authImportBrowserOptions{
		browser:    *browser,
		profile:    *profile,
		force:      *force,
		noInput:    *noInput,
		outputMode: mode,
	})
	return outcome.exitCode
}

// Both sign-in methods need the API and session store. Only offer a
// switch when the browser session itself is missing, unreadable or rejected.
func (cli invocation) runAuthImportBrowserWithOptions(cfg config.Config, options authImportBrowserOptions) signInOutcome {
	fail := func(code string, err error, exitCode int) signInOutcome {
		return signInOutcome{exitCode: cli.renderAuthCommandError("auth import-browser", code, err, options.outputMode, exitCode)}
	}
	browserFailure := func(code string, err error) signInOutcome {
		outcome := fail(code, err, 1)
		outcome.offerEmailLogin = true
		return outcome
	}
	browserName := strings.ToLower(strings.TrimSpace(options.browser))
	if browserName == "" {
		return fail("auth.input.browser_missing", errors.New("--browser is required (choose chrome, dia, or safari)"), 2)
	}
	if !authn.SupportedBrowser(browserName) {
		return fail("auth.input.browser_unsupported", fmt.Errorf("unsupported browser %q (choose chrome, dia, or safari)", browserName), 2)
	}
	if browserName == "safari" && strings.TrimSpace(options.profile) != "" {
		return fail("auth.input.profile_unsupported", errors.New("Safari does not support --profile; omit the flag"), 2)
	}
	if err := config.ValidateAuthUpdate(cfg.APIBaseURL); err != nil {
		return fail("auth.session.persist_blocked", err, 1)
	}
	interactive := !options.noInput && options.outputMode == authOutputHuman && cli.stdinIsTTY()
	current, preflightErr := cli.sessionReplacementPreflight(cfg)
	if preflightErr != nil {
		return signInOutcome{exitCode: cli.renderSessionReplacementPreflightError("auth import-browser", preflightErr, options.outputMode)}
	}

	const timeout = 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	api := authn.NewAPI(cfg.APIBaseURL, nil)
	candidates, warnings, err := authn.BrowserCandidates(ctx, cli.browserReaderFactory(), browserName, options.profile, time.Now())
	if err != nil {
		return browserFailure("auth.browser.read_failed", err)
	}
	valid, failures := authn.ValidBrowserCandidates(ctx, api, candidates)
	if len(valid) == 0 {
		for _, failure := range failures {
			status := upnextretry.Status(failure)
			if status != http.StatusUnauthorized && status != http.StatusForbidden {
				err := errors.New("could not verify the browser session with Pocket Casts. Check your network connection and retry")
				return fail("auth.browser.verify_failed", err, 1)
			}
		}
		message := fmt.Sprintf("no valid Pocket Casts session found in %s", browserName)
		if len(failures) > 0 {
			message += fmt.Sprintf("; %s has a session, but Pocket Casts rejected it—sign in there again, then retry", authn.BrowserName(browserName))
		} else {
			message += "; " + authn.BrowserRecoveryHint(browserName, warnings)
		}
		return browserFailure("auth.browser.session_missing", errors.New(message))
	}

	selected, err := cli.selectBrowserCandidate(valid, interactive, options.setupReader)
	if err != nil {
		return fail("auth.browser.profile_required", err, 2)
	}
	prompted, err := cli.confirmSessionReplacement(current, selected.Session, options.force, interactive)
	if err != nil {
		return fail("auth.account.replace_required", err, 2)
	}
	if prompted || len(valid) > 1 {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()
	}
	installed, err := cli.installSession(ctx, cfg, api, selected.Session)
	if err != nil {
		return fail("auth.session.install_failed", err, 1)
	}
	return signInOutcome{sessionSaved: true, exitCode: cli.renderAuthSuccess("auth import-browser", installed, selected.Browser, authn.BrowserProfileName(selected.Profile), options.outputMode)}
}

func (cli commandHost) selectBrowserCandidate(candidates []authn.BrowserCandidate, interactive bool, setupReader *bufio.Reader) (authn.BrowserCandidate, error) {
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if !interactive || !cli.stdinIsTTY() {
		profiles := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			profiles = append(profiles, authn.BrowserProfileName(candidate.Profile))
		}
		return authn.BrowserCandidate{}, fmt.Errorf("multiple signed-in profiles found (%s); rerun with --profile", strings.Join(profiles, ", "))
	}
	out := cli.checkedStderr()
	fmt.Fprintln(out, "Multiple signed-in Pocket Casts profiles found:")
	for index, candidate := range candidates {
		fmt.Fprintf(out, "  %d. %s\n", index+1, authn.BrowserProfileName(candidate.Profile))
	}
	reader := setupReader
	if reader == nil {
		reader = bufio.NewReader(cli.stdin)
	}
	for {
		fmt.Fprint(out, "Choose a profile: ")
		if out.err != nil {
			return authn.BrowserCandidate{}, fmt.Errorf("write profile selection: %w", out.err)
		}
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
		fmt.Fprintf(out, "Choose a profile from 1 to %d.\n", len(candidates))
	}
}
