package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextretry"
)

type doctorCounts struct {
	Fail int `json:"fail"`
	OK   int `json:"ok"`
	Warn int `json:"warn"`
}

type doctorReport struct {
	AppliedFixes   []doctorFixResult `json:"applied_fixes,omitempty"`
	Checks         []doctorCheck     `json:"checks"`
	Counts         doctorCounts      `json:"counts"`
	Mode           string            `json:"mode"`
	Status         string            `json:"status"`
	SuggestedFixes []string          `json:"suggested_fixes"`
}

func (cli invocation) runDoctor(args []string, cfg config.Config) int {
	if len(args) > 0 && args[0] == "explain" {
		return cli.runDoctorExplain(args[1:])
	}

	fs := cli.commandFlags("doctor")
	jsonOut := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain tab-separated output")
	quick := fs.Bool("quick", false, "skip API validation checks")
	full := fs.Bool("full", false, "run full checks (default). API validation can refresh saved credentials. Use --quick to skip it")
	fix := fs.Bool("fix", false, "suggest repairs (use --apply to make supported changes)")
	apply := fs.Bool("apply", false, "apply supported doctor fixes (use with --fix)")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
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
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	includeAPIValidation := !*quick
	mode := "full"
	if *quick {
		mode = "quick"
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
	var fixes []string
	if *jsonOut || (*fix && !*plain) {
		fixes = doctorSuggestedFixes(checks, catalog)
	}
	appliedFixes := []doctorFixResult{}
	if *fix && *apply {
		appliedFixes = applyDoctorFixes(checks, catalog)
	}

	var writeErr error
	if *jsonOut {
		out := doctorReport{
			AppliedFixes: appliedFixes, Checks: checks,
			Counts: doctorCounts{Fail: failCount, OK: okCount, Warn: warnCount},
			Mode:   mode, Status: overall, SuggestedFixes: fixes,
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
	} else {
		out := cli.checkedStdout()
		fmt.Fprintln(out, "doctor status:", strings.ToUpper(overall))
		fmt.Fprintln(out, "doctor mode:", strings.ToUpper(mode))
		fmt.Fprintf(out, "checks: %d ok, %d warn, %d fail\n", okCount, warnCount, failCount)
		for _, c := range checks {
			fmt.Fprintf(out, "[%s] %s: %s\n", strings.ToUpper(c.Status), c.ID, displayField(c.Message))
			if strings.TrimSpace(c.Hint) != "" {
				fmt.Fprintf(out, "      next: %s\n", c.Hint)
			}
		}
		if *fix {
			if len(fixes) > 0 {
				fmt.Fprintln(out, "suggested fixes (dry guidance):")
				for _, cmd := range fixes {
					fmt.Fprintln(out, "  ", cmd)
				}
			} else {
				fmt.Fprintln(out, "suggested fixes: none")
			}
			if *apply {
				if len(appliedFixes) == 0 {
					fmt.Fprintln(out, "applied fixes: none")
				} else {
					fmt.Fprintln(out, "applied fixes:")
					for _, fx := range appliedFixes {
						fmt.Fprintf(out, "  [%s] %s - %s\n", strings.ToUpper(fx.Status), fx.Command, displayField(fx.Message))
					}
				}
			}
		}
		writeErr = out.err
	}
	if writeErr != nil {
		format := reportFormat(*jsonOut, *plain)
		if len(appliedFixes) > 0 {
			cli.errf("doctor: failed to write %s after attempting repairs: %v. Check config show --saved before retrying.\n", format, writeErr)
		} else {
			cli.errf("doctor: failed to write %s: %v\n", format, writeErr)
		}
		return 1
	}
	exitCode := 0
	if failCount > 0 || hasFailedDoctorFix(appliedFixes) {
		exitCode = 1
	}
	return exitCode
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
		if r.Status == "fail" {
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

	path := config.Path()
	if _, err := os.Stat(path); err != nil {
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
			Message: redactUserPath(path),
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

	var catalog doctorCatalog
	for i := range checks {
		code := checks[i].Code
		if code == "" {
			continue
		}
		if catalog == nil {
			catalog = cli.doctorCodeCatalogForBrowser(fallbackBrowser, target)
		}
		checks[i].Hint = catalog[code].Hint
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

type doctorExplanation struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Fix         string `json:"fix"`
	Title       string `json:"title"`
}

func (cli invocation) runDoctorExplain(args []string) int {
	fs := cli.commandFlags("doctor explain")
	list := fs.Bool("list", false, "list diagnostic codes, optionally matching words in the code, title or description")
	plain := fs.Bool("plain", false, "print codes only with --list, or one tab-separated explanation")
	jsonOut := fs.Bool("json", false, "print one explanation or an array of matching diagnostics")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if *jsonOut && *plain {
		cli.errln("doctor explain: use only one of --json or --plain")
		return 2
	}
	if *list {
		return cli.listDoctorCodes(fs.Args(), *jsonOut, *plain)
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 1); !ok {
		return code
	}
	code := strings.TrimSpace(fs.Arg(0))
	var fallbackBrowser string
	if code == "doctor.browser.app_missing" {
		fallbackBrowser, _ = cli.browserFallback("")
	}
	catalog := cli.doctorCodeCatalog(fallbackBrowser)
	entry, ok := catalog[code]
	if !ok {
		fmt.Fprintf(cli.stderr, "doctor explain: unknown code %q\n", code)
		if match := spellingHint(code, maps.Keys(catalog)); match != "" {
			cli.errf("hint: Try pocketcastsctl doctor explain %s\n", match)
		} else {
			cli.errln("hint: Run pocketcastsctl doctor explain --list to find a diagnostic code.")
		}
		return 2
	}
	if *jsonOut {
		out := doctorExplanation{Code: code, Description: entry.Description, Fix: entry.Hint, Title: entry.Title}
		return cli.renderJSON("doctor explain", out)
	}
	out := cli.checkedStdout()
	if *plain {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", code, plainQueueField(entry.Title), plainQueueField(entry.Description), plainQueueField(entry.Hint))
		return cli.plainStatus(fs.Name(), out.err)
	}
	fmt.Fprintf(out, "code: %s\n", code)
	fmt.Fprintf(out, "title: %s\n", entry.Title)
	fmt.Fprintf(out, "description: %s\n", entry.Description)
	fmt.Fprintf(out, "fix: %s\n", entry.Hint)
	fmt.Fprintf(out, "check: %s\n", entry.Check)
	return cli.outputStatus(fs.Name(), out.err)
}

// Directory entries describe the problem without probing installed browsers
// or selecting a machine-specific fix.
type doctorListing struct {
	Code        string `json:"code"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (cli invocation) listDoctorCodes(args []string, jsonOut, plain bool) int {
	words := strings.Fields(strings.ToLower(strings.Join(args, " ")))
	if len(args) > 0 && len(words) == 0 {
		cli.errln("doctor explain: supply search words or omit them to list all codes")
		return 2
	}
	catalog := cli.doctorCodeCatalog("")
	rows := make([]doctorListing, 0, len(catalog))
	for _, code := range slices.Sorted(maps.Keys(catalog)) {
		entry := catalog[code]
		if len(words) > 0 {
			text := strings.ToLower(code + " " + entry.Title + " " + entry.Description)
			if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
				continue
			}
		}
		rows = append(rows, doctorListing{Code: code, Title: entry.Title, Description: entry.Description})
	}
	if jsonOut {
		return cli.renderJSON("doctor explain", rows)
	}
	out := cli.checkedStdout()
	if len(rows) == 0 && !plain {
		fmt.Fprintln(out, "No diagnostics matched. Run pocketcastsctl doctor explain --list to see all codes.")
	}
	for _, row := range rows {
		if plain {
			fmt.Fprintln(out, row.Code)
		} else {
			fmt.Fprintf(out, "%-40s  %s\n", row.Code, row.Title)
		}
		if out.err != nil {
			break
		}
	}
	if plain {
		return cli.plainStatus("doctor explain", out.err)
	}
	return cli.outputStatus("doctor explain", out.err)
}

// doctorCodeEntry owns remediation metadata; probes only report observations.
type doctorCodeEntry struct {
	Title       string
	Description string
	Hint        string
	Check       string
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
	login := cli.cliCommand("auth login")
	importBrowser := cli.cliCommand("auth import-browser --browser dia")
	signInCommands := []string{login, importBrowser}
	signInHint := fmt.Sprintf("run `%s` or `%s`", login, importBrowser)
	initConfig := cli.cliCommand("config init")
	verify := cli.cliCommand("auth verify")
	inspectQueue := cli.cliCommand("queue api ls --raw")
	rejectedHint := fmt.Sprintf("run `%s` or import a fresh browser session", login)
	rejectedCommands := signInCommands
	if environmentTokenActive() {
		rejectedHint = rejectedEnvironmentHint
		rejectedCommands = []string{cli.cliCommand("auth verify --json")}
	}
	return doctorCatalog{
		"doctor.macos.automation.missing": {
			Title:       "AppleScript unavailable",
			Description: "The `osascript` executable is missing, so browser automation commands cannot run.",
			Hint:        "run on macOS with AppleScript support",
			Check:       "Run `command -v osascript` in this shell. If /usr/bin/osascript exists, check PATH.",
		},
		"doctor.browser.invalid_config": {
			Title:       "Invalid browser configuration",
			Description: "Configured browser or app name is not supported for automation.",
			Hint:        "set a supported browser via --browser or POCKETCASTS_BROWSER",
			Check:       "Compare `config show --saved` with `config show` for browser overrides.",
		},
		"doctor.browser.app_missing": {
			Title:       "Browser application missing",
			Description: "The configured browser name is valid, but the corresponding macOS application is not installed.",
			Hint:        browserHint,
			Check:       "Check the application name in `config show` against the installed .app name.",
			Commands:    browserCommands,
		},
		"doctor.browser.dia_unknown": {
			Title:       "Dia launch settings unavailable",
			Description: "The running process list could not be read.",
			Hint:        "check access to /bin/ps and retry the browser check",
			Check:       "Try `/bin/ps -p $$` in the same terminal to check process access.",
		},
		"doctor.browser.dia_not_running": {
			Title:       "Dia is not running",
			Description: "Dia must be launched with AppleScript JavaScript support before Web Player automation can run.",
			Hint:        loginHint(diaCommand) + " to launch Dia with AppleScript JavaScript support",
			Check:       "After signing in, use `web status --browser dia` to confirm the player tab is accessible.",
			Commands:    diaCommands,
		},
		"doctor.browser.dia_javascript_disabled": {
			Title:       "Dia JavaScript automation disabled",
			Description: "The running Dia process was not launched with --enable-applescript-javascript.",
			Hint:        "quit Dia, then " + loginHint(diaCommand),
			Check:       "Closing the last window can leave Dia running. Fully quit and relaunch it, then repeat `doctor --quick`.",
			Commands:    diaCommands,
		},
		"doctor.config.missing": {
			Title:       "Config file missing",
			Description: "No config file was found at the expected location.",
			Hint:        fmt.Sprintf("run `%s`", initConfig),
			Check:       "Confirm the destination with `config path` before creating the file.",
			Commands:    []string{initConfig},
			Repair:      doctorRepairConfigInit,
		},
		"doctor.auth.session_missing": {
			Title:       "API session missing",
			Description: "No environment, Keychain, or legacy API credential is available.",
			Hint:        signInHint,
			Check:       "After signing in, use `auth verify` to confirm the API accepts the session.",
			Commands:    signInCommands,
		},
		"doctor.auth.lookup_interrupted": {
			Title:       "Credential lookup interrupted",
			Description: "The local credential check was cancelled or timed out.",
			Hint:        credentialRetryHint,
			Check:       "Retry `auth status` and let the local lookup finish before replacing credentials.",
		},
		"doctor.auth.session_unavailable": {
			Title:       "API session unavailable",
			Description: "The active credential could not be read.",
			Hint:        keychainRecoveryHint,
			Check:       "Unlock the login Keychain and retry `auth status` before removing the saved session.",
		},
		"doctor.auth.conflicting_headers": {
			Title:       "Conflicting Authorization headers",
			Description: "The legacy configuration contains different credentials for the same header.",
			Hint:        headerConflictHint,
			Check:       "Inspect header names with `config show --saved`. Look for multiple spellings of Authorization.",
		},
		"doctor.auth.legacy_config": {
			Title:       "Legacy plaintext credential",
			Description: "The CLI is using a deprecated Authorization header from the JSON config.",
			Hint:        signInHint,
			Check:       "After migration, check the source in `auth status` and confirm the plaintext header is gone from `config show --saved`.",
			Commands:    signInCommands,
		},
		"doctor.auth.invalid": {
			Title:       "API session rejected",
			Description: "The API returned 401 after the active session was refreshed or could not be refreshed.",
			Hint:        rejectedHint,
			Check:       "Check `auth status` for an environment override. If active, replace or unset POCKETCASTS_ACCESS_TOKEN before signing in again.",
			Commands:    rejectedCommands,
		},
		"doctor.auth.unverified": {
			Title:       "Auth not verified",
			Description: "Auth could not be validated due to transient/API issues right now.",
			Hint:        fmt.Sprintf("retry `%s`", verify),
			Check:       "Use `auth status` to check local availability while verification is inconclusive. Keep the saved session pending a definitive result.",
			Commands:    []string{verify},
		},
		"doctor.auth.network.timeout": {
			Title:       "Auth validation timeout",
			Description: "API validation timed out before a response was received.",
			Hint:        fmt.Sprintf("check connectivity/VPN and retry `%s`", verify),
			Check:       "Run `doctor --quick` to isolate local checks from the stalled API request.",
			Commands:    []string{verify},
		},
		"doctor.auth.network.unreachable": {
			Title:       "Auth validation network issue",
			Description: "API validation failed due to DNS/connectivity/network transport errors.",
			Hint:        "check network access to Pocket Casts API and retry `" + verify + "`",
			Check:       "Confirm the API hostname in `config show` before troubleshooting DNS or proxy settings.",
			Commands:    []string{verify},
		},
		"doctor.auth.api.unavailable": {
			Title:       "Auth validation API unavailable",
			Description: "Pocket Casts API returned transient server errors during auth validation.",
			Hint:        fmt.Sprintf("retry later; if persistent, inspect with `%s`", inspectQueue),
			Check:       "Check for a retry delay before another request. Keep raw queue responses private.",
			Commands:    []string{inspectQueue},
		},
		"doctor.local_player.missing": {
			Title:       "No local player found",
			Description: "Neither `mpv` nor `afplay` was found on PATH.",
			Hint:        "install mpv for better local playback",
			Check:       "Run `command -v mpv` or `command -v afplay` in the shell that starts the CLI.",
			Commands:    []string{"brew install mpv"},
		},
		"doctor.picker.fzf_missing": {
			Title:       "fzf not installed",
			Description: "Interactive picker falls back to a basic prompt without `fzf`.",
			Hint:        "install fzf for a faster picker UX",
			Check:       "Try `queue api pick --no-play` to test selection without starting playback.",
			Commands:    []string{"brew install fzf"},
		},
	}
}

func classifyAuthValidationError(err error) (code, message string) {
	// HTTP 408 and 504 contain "timeout" even though the server responded.
	status := upnextretry.Status(err)
	var s string
	if status == 0 {
		s = strings.ToLower(err.Error())
	}
	switch {
	case status >= 500 && status < 600, strings.Contains(s, "http 5"):
		return "doctor.auth.api.unavailable", "Pocket Casts API unavailable during auth validation"
	case status == 0 && errors.Is(err, context.DeadlineExceeded), strings.Contains(s, "timeout"):
		return "doctor.auth.network.timeout", "auth validation timed out"
	case strings.Contains(s, "connection refused"), strings.Contains(s, "no such host"), strings.Contains(s, "network is unreachable"), strings.Contains(s, "connection reset"):
		return "doctor.auth.network.unreachable", "auth validation failed due to network/connectivity"
	default:
		return "doctor.auth.unverified", fmt.Sprintf("unable to validate auth now (%v)", err)
	}
}
