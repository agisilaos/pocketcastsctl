package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runDoctor(args []string, cfg config.Config) int {
	if len(args) > 0 && args[0] == "explain" {
		return cli.runDoctorExplain(args[1:])
	}

	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain tab-separated output")
	quick := fs.Bool("quick", false, "skip API validation checks")
	full := fs.Bool("full", false, "run full checks (default). API validation can refresh saved credentials. Use --quick to skip it")
	fix := fs.Bool("fix", false, "suggest repairs (use --apply to make supported changes)")
	apply := fs.Bool("apply", false, "apply supported doctor fixes (use with --fix)")
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if *jsonOut && *plain {
		fmt.Fprintln(cli.stderr, "doctor: use only one of --json or --plain")
		return 2
	}
	if *quick && *full {
		fmt.Fprintln(cli.stderr, "doctor: use only one of --quick or --full")
		return 2
	}
	if *apply && !*fix {
		fmt.Fprintln(cli.stderr, "doctor: --apply requires --fix")
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl doctor [--json|--plain] [--quick|--full] [--fix [--apply]]")
		return 2
	}
	includeAPIValidation := true
	if *quick {
		includeAPIValidation = false
	}
	if !*jsonOut && !*plain {
		if includeAPIValidation {
			fmt.Fprintln(cli.stderr, "doctor: running full checks (includes API auth validation; this may take a few seconds)")
		} else {
			fmt.Fprintln(cli.stderr, "doctor: running quick checks (skips API auth validation)")
		}
	}

	checks, catalog := cli.collectDoctorChecks(cfg, includeAPIValidation)
	okCount, warnCount, failCount := summarizeDoctorChecks(checks)
	overall := "ok"
	if failCount > 0 {
		overall = "fail"
	} else if warnCount > 0 {
		overall = "warn"
	}
	fixes := doctorSuggestedFixes(checks, catalog)
	appliedFixes := []doctorFixResult{}
	if *fix && *apply {
		appliedFixes = applyDoctorFixes(checks, catalog)
	}

	var writeErr error
	if *jsonOut {
		out := map[string]any{
			"status": overall,
			"mode":   map[bool]string{true: "full", false: "quick"}[includeAPIValidation],
			"counts": map[string]int{
				"ok":   okCount,
				"warn": warnCount,
				"fail": failCount,
			},
			"checks":          checks,
			"suggested_fixes": fixes,
		}
		if len(appliedFixes) > 0 {
			out["applied_fixes"] = appliedFixes
		}
		writeErr = cli.printJSON(out)
	} else if *plain {
		out := cli.checkedStdout()
		for _, c := range checks {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", c.Status, c.ID, c.Code, plainQueueField(c.Message))
		}
		for _, fx := range appliedFixes {
			fmt.Fprintf(out, "%s\tdoctor_fix\t%s\t%s\n", fx.Status, plainQueueField(fx.Action), plainQueueField(fx.Message))
		}
		writeErr = out.err
	}
	if writeErr != nil {
		if len(appliedFixes) > 0 {
			cli.errf("doctor: failed to write %s after attempting repairs: %v. Check config show --saved before retrying.\n", reportFormat(*jsonOut), writeErr)
		} else {
			cli.errf("doctor: failed to write %s: %v\n", reportFormat(*jsonOut), writeErr)
		}
		return 1
	}
	if *jsonOut || *plain {
		if failCount > 0 || hasFailedDoctorFix(appliedFixes) {
			return 1
		}
		return 0
	}

	fmt.Fprintln(cli.stdout, "doctor status:", strings.ToUpper(overall))
	if includeAPIValidation {
		fmt.Fprintln(cli.stdout, "doctor mode: FULL")
	} else {
		fmt.Fprintln(cli.stdout, "doctor mode: QUICK")
	}
	fmt.Fprintf(cli.stdout, "checks: %d ok, %d warn, %d fail\n", okCount, warnCount, failCount)
	for _, c := range checks {
		fmt.Fprintf(cli.stdout, "[%s] %s: %s\n", strings.ToUpper(c.Status), c.ID, c.Message)
		if strings.TrimSpace(c.Hint) != "" {
			fmt.Fprintf(cli.stdout, "      next: %s\n", c.Hint)
		}
	}
	if *fix {
		if len(fixes) > 0 {
			fmt.Fprintln(cli.stdout, "suggested fixes (dry guidance):")
			for _, cmd := range fixes {
				fmt.Fprintln(cli.stdout, "  ", cmd)
			}
		} else {
			fmt.Fprintln(cli.stdout, "suggested fixes: none")
		}
		if *apply {
			if len(appliedFixes) == 0 {
				fmt.Fprintln(cli.stdout, "applied fixes: none")
			} else {
				fmt.Fprintln(cli.stdout, "applied fixes:")
				for _, fx := range appliedFixes {
					fmt.Fprintf(cli.stdout, "  [%s] %s - %s\n", strings.ToUpper(fx.Status), fx.Command, fx.Message)
				}
			}
		}
	}
	if failCount > 0 || hasFailedDoctorFix(appliedFixes) {
		return 1
	}
	return 0
}

type doctorFixResult struct {
	Action  string `json:"action"`
	Command string `json:"command"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

func applyDoctorFixes(checks []doctorCheck, catalog doctorCatalog) []doctorFixResult {
	actions := planDoctorFixes(checks, catalog)

	results := make([]doctorFixResult, 0, len(actions))
	for _, action := range actions {
		res := doctorFixResult{
			Action:  string(action.Action),
			Command: action.Command,
			Status:  "ok",
			Message: "applied",
		}
		switch action.Action {
		case doctorRepairConfigInit:
			if _, err := os.Stat(config.Path()); err == nil {
				res.Message = "config already exists; skipped"
			} else if !errors.Is(err, os.ErrNotExist) {
				res.Status = "fail"
				res.Message = fmt.Sprintf("stat config: %v", err)
			} else if err := config.Init(false); err != nil {
				res.Status = "fail"
				res.Message = fmt.Sprintf("write config: %v", err)
			} else {
				res.Message = fmt.Sprintf("wrote default config to %s", redactUserPath(config.Path()))
			}
		default:
			res.Status = "fail"
			res.Message = "unknown fix action"
		}
		results = append(results, res)
	}

	return results
}

func hasFailedDoctorFix(results []doctorFixResult) bool {
	for _, r := range results {
		if strings.TrimSpace(r.Status) == "fail" {
			return true
		}
	}
	return false
}

func (cli invocation) collectDoctorChecks(cfg config.Config, includeAPIValidation bool) ([]doctorCheck, doctorCatalog) {
	var fallbackBrowser string
	checks := make([]doctorCheck, 0, 9)

	if _, err := cli.lookPath("osascript"); err != nil {
		checks = append(checks, doctorCheck{
			ID:      "macos_automation",
			Status:  "fail",
			Code:    "doctor.macos.automation.missing",
			Message: "osascript not found",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:      "macos_automation",
			Status:  "ok",
			Message: "osascript available",
		})
	}

	target := cli.newBrowserTarget(cfg.Browser, cfg.BrowserApp, cfg.URLContains)
	if _, err := cli.webControllerFactory(browsercontrol.Options{
		Browser:     cfg.Browser,
		BrowserApp:  cfg.BrowserApp,
		URLContains: cfg.URLContains,
	}); err != nil {
		checks = append(checks, doctorCheck{
			ID:      "browser_config",
			Status:  "fail",
			Code:    "doctor.browser.invalid_config",
			Message: err.Error(),
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:      "browser_config",
			Status:  "ok",
			Message: fmt.Sprintf("browser=%q url_contains=%q", target.Name, cfg.URLContains),
		})

		appName := target.AppName
		if err := target.applicationError(); err != nil {
			fallbackBrowser, _ = cli.browserFallback(appName)
			checks = append(checks, doctorCheck{
				ID:      "browser_application",
				Status:  "fail",
				Code:    "doctor.browser.app_missing",
				Message: err.Error(),
			})
		} else {
			checks = append(checks, doctorCheck{
				ID:      "browser_application",
				Status:  "ok",
				Message: fmt.Sprintf("%s installed", appName),
			})
			if target.isDia() {
				state := cli.inspectDiaProcess(appName)
				switch state {
				case diaUnknown:
					checks = append(checks, doctorCheck{
						ID: "browser_javascript", Status: "warn",
						Code: "doctor.browser.dia_unknown", Message: "Could not inspect Dia launch settings",
					})
				case diaNotRunning:
					checks = append(checks, doctorCheck{
						ID:      "browser_javascript",
						Status:  "warn",
						Code:    "doctor.browser.dia_not_running",
						Message: "Dia is not running",
					})
				case diaJavaScriptDisabled:
					checks = append(checks, doctorCheck{
						ID:      "browser_javascript",
						Status:  "fail",
						Code:    "doctor.browser.dia_javascript_disabled",
						Message: "Dia is running without AppleScript JavaScript support",
					})
				default:
					checks = append(checks, doctorCheck{
						ID:      "browser_javascript",
						Status:  "ok",
						Message: "Dia AppleScript JavaScript support enabled",
					})
				}
			}
		}
	}

	if _, err := os.Stat(config.Path()); err != nil {
		checks = append(checks, doctorCheck{
			ID:      "config_file",
			Status:  "warn",
			Code:    "doctor.config.missing",
			Message: "config file not found",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:      "config_file",
			Status:  "ok",
			Message: redactUserPath(config.Path()),
		})
	}

	authCheck := cli.appRuntime().NewAuthCheck(cfg)
	authCtx, authCancel := context.WithTimeout(context.Background(), 5*time.Second)
	authSession, authErr := authCheck.Snapshot(authCtx)
	authCancel()
	authConfigured := authErr == nil
	if authConfigured && authSession.Source != authn.SourceLegacy {
		checks = append(checks, doctorCheck{
			ID:      "api_session",
			Status:  "ok",
			Message: fmt.Sprintf("API session available from %s", authSession.Source),
		})
	} else if authConfigured {
		checks = append(checks, doctorCheck{
			ID:      "api_session",
			Status:  "warn",
			Code:    "doctor.auth.legacy_config",
			Message: "legacy plaintext Authorization config is in use",
		})
	} else {
		code := "doctor.auth.session_unavailable"
		if errors.Is(authErr, authn.ErrNotConfigured) {
			code = "doctor.auth.session_missing"
		} else if errors.Is(authErr, context.Canceled) || errors.Is(authErr, context.DeadlineExceeded) {
			code = "doctor.auth.lookup_interrupted"
		} else if _, conflict := errors.AsType[*authutil.ConflictingAuthorizationError](authErr); conflict {
			code = "doctor.auth.conflicting_headers"
		}
		checks = append(checks, doctorCheck{
			ID:      "api_session",
			Status:  "warn",
			Code:    code,
			Message: authErr.Error(),
		})
	}

	if authConfigured && includeAPIValidation {
		if err := authCheck.Verify(context.Background()); err != nil {
			if authutil.IsUnauthorizedError(err) {
				checks = append(checks, doctorCheck{
					ID:      "auth_validation",
					Status:  "fail",
					Code:    "doctor.auth.invalid",
					Message: "API session rejected (401 Unauthorized)",
				})
			} else {
				code, msg := classifyAuthValidationError(err)
				checks = append(checks, doctorCheck{
					ID:      "auth_validation",
					Status:  "warn",
					Code:    code,
					Message: msg,
				})
			}
		} else {
			checks = append(checks, doctorCheck{
				ID:      "auth_validation",
				Status:  "ok",
				Message: "API session verified",
			})
		}
	}

	if _, err := cli.lookPath("mpv"); err == nil {
		checks = append(checks, doctorCheck{
			ID:      "local_player",
			Status:  "ok",
			Message: "mpv available",
		})
	} else if _, err := cli.lookPath("afplay"); err == nil {
		checks = append(checks, doctorCheck{
			ID:      "local_player",
			Status:  "ok",
			Message: "afplay available",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:      "local_player",
			Status:  "warn",
			Code:    "doctor.local_player.missing",
			Message: "no local player found (mpv/afplay)",
		})
	}

	if _, err := cli.lookPath("fzf"); err != nil {
		checks = append(checks, doctorCheck{
			ID:      "picker_optional",
			Status:  "warn",
			Code:    "doctor.picker.fzf_missing",
			Message: "fzf not found (interactive picker will use basic prompt)",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:      "picker_optional",
			Status:  "ok",
			Message: "fzf available",
		})
	}

	catalog := cli.doctorCodeCatalogForBrowser(fallbackBrowser, target)
	for i := range checks {
		checks[i].Hint = catalog[checks[i].Code].Hint
	}
	return checks, catalog
}

func summarizeDoctorChecks(checks []doctorCheck) (okCount, warnCount, failCount int) {
	for _, c := range checks {
		switch c.Status {
		case "ok":
			okCount++
		case "warn":
			warnCount++
		case "fail":
			failCount++
		}
	}
	return okCount, warnCount, failCount
}

func doctorSuggestedFixes(checks []doctorCheck, catalog doctorCatalog) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, c := range checks {
		if c.Status == "ok" {
			continue
		}
		for _, command := range catalog[c.Code].Commands {
			if !seen[command] {
				seen[command] = true
				out = append(out, command)
			}
		}
	}
	return out
}

type doctorRepairKind string

const doctorRepairConfigInit doctorRepairKind = "config_init"

type doctorFixAction struct {
	Action  doctorRepairKind
	Command string
}

func planDoctorFixes(checks []doctorCheck, catalog doctorCatalog) []doctorFixAction {
	actions := []doctorFixAction{}
	seen := map[doctorRepairKind]bool{}
	for _, c := range checks {
		entry := catalog[c.Code]
		if c.Status == "ok" || entry.Repair == "" || seen[entry.Repair] {
			continue
		}
		seen[entry.Repair] = true
		actions = append(actions, doctorFixAction{Action: entry.Repair, Command: entry.Commands[0]})
	}
	return actions
}

func (cli invocation) runDoctorExplain(args []string) int {
	// Allow bool flags to appear before or after positional args.
	reordered := make([]string, 0, len(args))
	positionals := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			reordered = append(reordered, arg)
			continue
		}
		positionals = append(positionals, arg)
	}
	reordered = append(reordered, positionals...)

	fs := flag.NewFlagSet("doctor explain", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	jsonOut := fs.Bool("json", false, "output JSON")
	if err := cli.parseCommandFlags(fs, reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(cli.stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(cli.stderr, "usage: pocketcastsctl doctor explain <code> [--json]")
		return 2
	}
	code := strings.TrimSpace(fs.Arg(0))
	var fallbackBrowser string
	if code == "doctor.browser.app_missing" {
		fallbackBrowser, _ = cli.browserFallback("")
	}
	entry, ok := cli.doctorCodeCatalog(fallbackBrowser)[code]
	if !ok {
		fmt.Fprintf(cli.stderr, "doctor explain: unknown code %q\n", code)
		return 2
	}
	if *jsonOut {
		out := map[string]string{
			"code":        code,
			"title":       entry.Title,
			"description": entry.Description,
			"fix":         entry.Hint,
		}
		return cli.renderJSON("doctor explain", out)
	}
	fmt.Fprintf(cli.stdout, "code: %s\n", code)
	fmt.Fprintf(cli.stdout, "title: %s\n", entry.Title)
	fmt.Fprintf(cli.stdout, "description: %s\n", entry.Description)
	fmt.Fprintf(cli.stdout, "fix: %s\n", entry.Hint)
	return 0
}

// doctorCodeEntry owns remediation metadata; probes only report observations.
type doctorCodeEntry struct {
	Title       string
	Description string
	Hint        string
	Commands    []string
	Repair      doctorRepairKind
}

type doctorCatalog map[string]doctorCodeEntry

// fallbackBrowser is a direct probe observation, not a catalog callback.
func (cli invocation) doctorCodeCatalog(fallbackBrowser string) doctorCatalog {
	return cli.doctorCodeCatalogForBrowser(fallbackBrowser, browserTarget{})
}

func (cli invocation) doctorCodeCatalogForBrowser(fallbackBrowser string, target browserTarget) doctorCatalog {
	if !target.isDia() {
		target = cli.newBrowserTarget("dia", "", "")
	}
	diaCommand := target.loginCommand()
	var diaCommands []string
	if diaCommand != "" {
		diaCommands = []string{diaCommand}
	}

	browserHint := "install the configured browser or select an installed browser with `--browser`"
	var browserCommands []string
	if fallbackBrowser != "" {
		browserCommands = []string{cli.cliCommand("config set browser " + fallbackBrowser)}
		browserHint = fmt.Sprintf("run `%s`", browserCommands[0])
	}
	rejectedHint := fmt.Sprintf("run `%s` or import a fresh browser session", cli.cliCommand("auth login"))
	rejectedCommands := []string{cli.cliCommand("auth login"), cli.cliCommand("auth import-browser --browser dia")}
	if environmentTokenActive() {
		rejectedHint = rejectedEnvironmentHint
		rejectedCommands = []string{cli.cliCommand("auth verify --json")}
	}
	return doctorCatalog{
		"doctor.macos.automation.missing": {
			Title:       "AppleScript unavailable",
			Description: "The `osascript` executable is missing, so browser automation commands cannot run.",
			Hint:        "run on macOS with AppleScript support",
		},
		"doctor.browser.invalid_config": {
			Title:       "Invalid browser configuration",
			Description: "Configured browser or app name is not supported for automation.",
			Hint:        "set a supported browser via --browser or POCKETCASTS_BROWSER",
		},
		"doctor.browser.app_missing": {
			Title:       "Browser application missing",
			Description: "The configured browser name is valid, but the corresponding macOS application is not installed.",
			Hint:        browserHint,
			Commands:    browserCommands,
		},
		"doctor.browser.dia_unknown": {
			Title:       "Dia launch settings unavailable",
			Description: "The running process list could not be read.",
			Hint:        "check access to /bin/ps and retry the browser check",
		},
		"doctor.browser.dia_not_running": {
			Title:       "Dia is not running",
			Description: "Dia must be launched with AppleScript JavaScript support before Web Player automation can run.",
			Hint:        loginHint(diaCommand) + " to launch Dia with AppleScript JavaScript support",
			Commands:    diaCommands,
		},
		"doctor.browser.dia_javascript_disabled": {
			Title:       "Dia JavaScript automation disabled",
			Description: "The running Dia process was not launched with --enable-applescript-javascript.",
			Hint:        "quit Dia, then " + loginHint(diaCommand),
			Commands:    diaCommands,
		},
		"doctor.config.missing": {
			Title:       "Config file missing",
			Description: "No config file was found at the expected location.",
			Hint:        fmt.Sprintf("run `%s`", cli.cliCommand("config init")),
			Commands:    []string{cli.cliCommand("config init")},
			Repair:      doctorRepairConfigInit,
		},
		"doctor.auth.session_missing": {
			Title:       "API session missing",
			Description: "No environment, Keychain, or legacy API credential is available.",
			Hint:        fmt.Sprintf("run `%s` or `%s`", cli.cliCommand("auth login"), cli.cliCommand("auth import-browser --browser dia")),
			Commands:    []string{cli.cliCommand("auth login"), cli.cliCommand("auth import-browser --browser dia")},
		},
		"doctor.auth.lookup_interrupted": {
			Title:       "Credential lookup interrupted",
			Description: "The local credential check was cancelled or timed out.",
			Hint:        credentialRetryHint,
		},
		"doctor.auth.session_unavailable": {
			Title:       "API session unavailable",
			Description: "The active credential could not be read.",
			Hint:        keychainRecoveryHint,
		},
		"doctor.auth.conflicting_headers": {
			Title:       "Conflicting Authorization headers",
			Description: "The legacy configuration contains different credentials for the same header.",
			Hint:        headerConflictHint,
		},
		"doctor.auth.legacy_config": {
			Title:       "Legacy plaintext credential",
			Description: "The CLI is using a deprecated Authorization header from the JSON config.",
			Hint:        fmt.Sprintf("run `%s` or `%s`", cli.cliCommand("auth login"), cli.cliCommand("auth import-browser --browser dia")),
			Commands:    []string{cli.cliCommand("auth login"), cli.cliCommand("auth import-browser --browser dia")},
		},
		"doctor.auth.invalid": {
			Title:       "API session rejected",
			Description: "The API returned 401 after the active session was refreshed or could not be refreshed.",
			Hint:        rejectedHint,
			Commands:    rejectedCommands,
		},
		"doctor.auth.unverified": {
			Title:       "Auth not verified",
			Description: "Auth could not be validated due to transient/API issues right now.",
			Hint:        fmt.Sprintf("retry `%s`", cli.cliCommand("auth verify")),
			Commands:    []string{cli.cliCommand("auth verify")},
		},
		"doctor.auth.network.timeout": {
			Title:       "Auth validation timeout",
			Description: "API validation timed out before a response was received.",
			Hint:        fmt.Sprintf("check connectivity/VPN and retry `%s`", cli.cliCommand("auth verify")),
			Commands:    []string{cli.cliCommand("auth verify")},
		},
		"doctor.auth.network.unreachable": {
			Title:       "Auth validation network issue",
			Description: "API validation failed due to DNS/connectivity/network transport errors.",
			Hint:        "check network access to Pocket Casts API and retry `" + cli.cliCommand("auth verify") + "`",
			Commands:    []string{cli.cliCommand("auth verify")},
		},
		"doctor.auth.api.unavailable": {
			Title:       "Auth validation API unavailable",
			Description: "Pocket Casts API returned transient server errors during auth validation.",
			Hint:        fmt.Sprintf("retry later; if persistent, inspect with `%s`", cli.cliCommand("queue api ls --raw")),
			Commands:    []string{cli.cliCommand("queue api ls --raw")},
		},
		"doctor.local_player.missing": {
			Title:       "No local player found",
			Description: "Neither `mpv` nor `afplay` was found on PATH.",
			Hint:        "install mpv for better local playback",
			Commands:    []string{"brew install mpv"},
		},
		"doctor.picker.fzf_missing": {
			Title:       "fzf not installed",
			Description: "Interactive picker falls back to a basic prompt without `fzf`.",
			Hint:        "install fzf for a faster picker UX",
			Commands:    []string{"brew install fzf"},
		},
	}
}

func classifyAuthValidationError(err error) (code, message string) {
	if err == nil {
		return "doctor.auth.unverified", "unable to validate auth now"
	}
	s := strings.ToLower(strings.TrimSpace(err.Error()))
	switch {
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(s, "timeout"):
		return "doctor.auth.network.timeout", "auth validation timed out"
	case strings.Contains(s, "connection refused"), strings.Contains(s, "no such host"), strings.Contains(s, "network is unreachable"), strings.Contains(s, "connection reset"):
		return "doctor.auth.network.unreachable", "auth validation failed due to network/connectivity"
	case strings.Contains(s, "http 5"):
		return "doctor.auth.api.unavailable", "Pocket Casts API unavailable during auth validation"
	default:
		return "doctor.auth.unverified", fmt.Sprintf("unable to validate auth now (%v)", err)
	}
}
