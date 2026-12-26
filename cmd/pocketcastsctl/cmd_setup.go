package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

type setupStep struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`

	errorPrinted bool // The interactive command already printed the specific error.
}

type setupReport struct {
	Status      string      `json:"status"`
	Mode        string      `json:"mode"`
	Command     string      `json:"command"`
	APIVerified *bool       `json:"api_verified,omitempty"`
	Steps       []setupStep `json:"steps"`
	Next        []string    `json:"next,omitempty"`
	Error       string      `json:"error,omitempty"`
}

// setupOutcome keeps a step's report data and exit policy together. Warnings and
// skipped authentication are non-blocking; auth failures preserve their code.
type setupOutcome struct {
	step     setupStep
	exitCode int
	next     []string
}

type setupOptions struct {
	jsonOut  bool
	plainOut bool
	noInput  bool
}

func runSetup(args []string, cfg config.Config, loadConfig configLoader) int {
	subcmd := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "run", "check", "auth", "verify":
			subcmd = args[0]
			args = args[1:]
		default:
			fmt.Fprintf(os.Stderr, "unknown setup subcommand: %s\n", args[0])
			fmt.Fprintln(os.Stderr, "usage: pocketcastsctl setup [run|check|auth|verify] [--json|--plain] [--no-input]")
			return 2
		}
	}

	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), setupHelpText+"\nFlags:")
		fs.PrintDefaults()
	}
	jsonOut := fs.Bool("json", false, "output JSON onboarding report")
	plainOut := fs.Bool("plain", false, "plain key/value output")
	noInput := fs.Bool("no-input", false, "disable interactive prompts")
	if err := parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(os.Stderr, "failed to parse flags: %v\n", err)
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: pocketcastsctl setup [run|check|auth|verify] [--json|--plain] [--no-input]")
		return 2
	}
	if *jsonOut && *plainOut {
		fmt.Fprintln(os.Stderr, "setup: use only one of --json or --plain")
		return 2
	}

	opts := setupOptions{
		jsonOut:  *jsonOut,
		plainOut: *plainOut,
		noInput:  *noInput || *jsonOut || *plainOut || !stdinIsTerminal(),
	}
	mode := "interactive"
	if opts.noInput {
		mode = "agentic"
	}
	report := setupReport{
		Mode:    mode,
		Command: subcmd,
		Steps:   make([]setupStep, 0, 4),
	}

	addStep := func(outcome setupOutcome) int {
		report.Steps = append(report.Steps, outcome.step)
		if outcome.next != nil {
			report.Next = outcome.next
		}
		return outcome.exitCode
	}
	finish := func(code int) int {
		// Derive aggregate fields only from the emitted steps. A later success
		// cannot erase an earlier warning, skip, or failure.
		report.Status = "ok"
		verified := false
		for _, step := range report.Steps {
			if step.ID == "verify" {
				verified = step.Status == "ok"
			}
			switch step.Status {
			case "fail":
				report.Status = "fail"
				report.Error = step.Message
			case "warn", "skip":
				if report.Status == "ok" {
					report.Status = "warn"
				}
			}
		}
		if subcmd == "run" || subcmd == "verify" {
			report.APIVerified = &verified
		}
		return renderSetupOutput(report, opts, code)
	}

	cfgNow := cfg
	switch subcmd {
	case "check":
		return finish(addStep(setupStepCheck(cfgNow, subcmd)))
	case "auth":
		return finish(addStep(setupStepAuth(cfgNow, opts)))
	case "verify":
		return finish(addStep(setupStepVerify(cfgNow)))
	case "run":
		if code := addStep(setupStepCheck(cfgNow, subcmd)); code != 0 {
			return finish(code)
		}
		auth := setupStepAuth(cfgNow, opts)
		if code := addStep(auth); code != 0 {
			return finish(code)
		}
		reloaded, err := loadConfig()
		if err != nil {
			return finish(addStep(setupOutcome{
				step: setupStep{
					ID: "config", Status: "fail",
					Message: fmt.Sprintf("failed to reload config: %v", err),
					Hint:    fmt.Sprintf("run `%s` to locate the config file", cliCommand("config path")),
				},
				exitCode: 1,
			}))
		}
		cfgNow = reloaded
		if err := setupAuthStatus(cfgNow); err != nil {
			if !errors.Is(err, authn.ErrNotConfigured) {
				return finish(addStep(setupSessionUnavailable("config", err.Error())))
			}
			// The usual no-input path already has an auth skip. If credentials
			// disappeared during reload, make that warning visible as a step too.
			if auth.step.Status != "skip" {
				addStep(setupOutcome{step: setupStep{
					ID: "config", Status: "warn", Message: "auth not configured after config reload",
					Hint: "run `pocketcastsctl auth login` or import a browser session",
				}})
			}
			return finish(0)
		}
		if code := addStep(setupStepVerify(cfgNow)); code != 0 {
			return finish(code)
		}
		fmt.Fprintln(os.Stderr, "setup step 4/4: ready")
		return finish(addStep(setupOutcome{
			step: setupStep{ID: "ready", Status: "ok", Message: "setup complete"},
			next: []string{"pocketcastsctl queue api ls"},
		}))
	default:
		return finish(addStep(setupOutcome{
			step: setupStep{ID: "setup", Status: "fail", Message: "unknown setup command"}, exitCode: 2,
		}))
	}
}

func setupStepCheck(cfg config.Config, command string) setupOutcome {
	fmt.Fprintln(os.Stderr, "setup step 1/4: run quick environment checks")
	checks, _ := collectDoctorChecks(cfg, false)
	// Only the guided flow can proceed without Web Player automation.
	// Keep invalid settings and standalone diagnostics strict.
	var webIssues, notices []string
	var webFailed, noPlayer bool
	for _, check := range checks {
		if check.Status == "ok" {
			continue
		}
		switch check.Code {
		case "doctor.browser.app_missing", "doctor.macos.automation.missing",
			"doctor.browser.dia_javascript_disabled", "doctor.browser.dia_not_running":
			webIssues = append(webIssues, check.Message)
			webFailed = webFailed || check.Status == "fail"
		case "doctor.config.missing":
			notices = append(notices, "Using default settings.")
		case "doctor.picker.fzf_missing":
			notices = append(notices, "Using the basic picker without fzf.")
		case "doctor.auth.session_missing":
			if strings.TrimSpace(cfg.Auth.SessionKey) != "" {
				return setupSessionUnavailable("check", check.Message)
			}
			notices = append(notices, "Sign-in required.")
		case "doctor.local_player.missing":
			noPlayer = true
			notices = append(notices, "Local playback requires mpv or afplay.")
		default:
			if check.Status == "fail" {
				return setupOutcome{step: setupStep{
					ID: "check", Status: "fail", Message: check.Message,
					Hint: "run `pocketcastsctl doctor --full --fix`",
				}, exitCode: 1}
			}
			notices = append(notices, check.Message+".")
		}
	}
	if len(webIssues) > 0 {
		message := "Web Player: " + strings.Join(webIssues, ", ") + "."
		if webFailed && command == "check" {
			return setupOutcome{step: setupStep{
				ID: "check", Status: "fail", Message: message,
				Hint: "For Up Next, run `pocketcastsctl setup --json` and check api_verified. For the Web Player, run `pocketcastsctl doctor --quick`.",
			}, exitCode: 1}
		}
		if noPlayer {
			message += " You can still use Up Next."
		} else {
			message += " You can still use Up Next and local playback."
		}
		notices = append([]string{message}, notices...)
	}
	if len(notices) > 0 {
		message := strings.Join(notices, " ")
		const hint = "run `pocketcastsctl doctor --quick` for details"
		fmt.Fprintln(os.Stderr, "setup:", message)
		return setupOutcome{step: setupStep{ID: "check", Status: "warn", Message: message, Hint: hint}}
	}
	fmt.Fprintln(os.Stderr, "setup: quick checks passed")
	return setupOutcome{step: setupStep{ID: "check", Status: "ok", Message: "quick checks passed"}}
}

func setupStepAuth(cfg config.Config, opts setupOptions) setupOutcome {
	fmt.Fprintln(os.Stderr, "setup step 2/4: ensure auth is configured")
	if err := setupAuthStatus(cfg); err == nil {
		return setupOutcome{step: setupStep{ID: "auth", Status: "ok", Message: "auth configured"}}
	} else if !errors.Is(err, authn.ErrNotConfigured) {
		return setupSessionUnavailable("auth", err.Error())
	}
	if opts.noInput {
		return setupOutcome{step: setupStep{
			ID:      "auth",
			Status:  "skip",
			Message: "auth setup skipped in non-interactive mode",
			Hint:    "pipe a password to `pocketcastsctl auth login --email <address> --password-stdin` or run `pocketcastsctl auth import-browser --browser <chrome|dia|safari>`",
		}, next: []string{
			"pocketcastsctl auth login --email <address> --password-stdin",
			"pocketcastsctl auth import-browser --browser <chrome|dia|safari> [--profile <name>]",
		}}
	}
	fmt.Fprintln(os.Stderr, "How would you like to sign in?")
	fmt.Fprintln(os.Stderr, "  1. Use your Pocket Casts email and password")
	fmt.Fprintln(os.Stderr, "  2. Import a signed-in session from Chrome, Dia or Safari")
	canceled := setupOutcome{step: setupStep{
		ID: "auth", Status: "fail", Message: "sign-in canceled",
		Hint: "run `pocketcastsctl setup` in a terminal",
	}, exitCode: 2}
	reader := bufio.NewReader(os.Stdin)
	answer, ok := promptSignIn(reader, "Method [1]: ", "Choose 1 or 2.", func(s string) bool {
		return s == "" || s == "1" || s == "2"
	})
	if !ok {
		return canceled
	}
	if answer == "" || answer == "1" {
		return setupEmailLogin(cfg, "")
	}
	browser, ok := promptSignIn(reader, "Browser (chrome, dia or safari): ",
		"Choose chrome, dia or safari to import a session.", authn.SupportedBrowser)
	if !ok {
		return canceled
	}
	code, browserFailure := runAuthImportBrowserWithOptions(cfg, authImportBrowserOptions{browser: browser, setupReader: reader})
	if code != 0 {
		retry := fmt.Sprintf("`pocketcastsctl auth import-browser --browser %s`", browser)
		if browserFailure && offerEmailLogin(reader) {
			return setupEmailLogin(cfg, retry)
		}
		return setupOutcome{step: setupStep{
			ID:      "auth",
			Status:  "fail",
			Message: "browser session import failed",
			Hint:    "run " + retry,
		}, exitCode: code}
	}
	return setupOutcome{step: setupStep{ID: "auth", Status: "ok", Message: "browser session imported"}}
}

func offerEmailLogin(reader *bufio.Reader) bool {
	answer, ok := promptSignIn(reader, "Sign in with email and password instead? [y/N]: ",
		"Choose yes or no.", func(s string) bool {
			return s == "" || s == "y" || s == "yes" || s == "n" || s == "no"
		})
	return ok && (answer == "y" || answer == "yes")
}

func setupEmailLogin(cfg config.Config, browserRetry string) setupOutcome {
	if code := runAuthLogin(nil, cfg); code != 0 {
		hint := "run `pocketcastsctl auth login`"
		if browserRetry != "" {
			hint += " or retry " + browserRetry
		}
		return setupOutcome{step: setupStep{
			ID: "auth", Status: "fail", Message: "terminal login failed", Hint: hint, errorPrinted: true,
		}, exitCode: code}
	}
	return setupOutcome{step: setupStep{ID: "auth", Status: "ok", Message: "terminal login complete"}}
}

func setupAuthStatus(cfg config.Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := newAuthManager(cfg).Snapshot(ctx)
	return err
}

func setupSessionUnavailable(step, message string) setupOutcome {
	return setupOutcome{step: setupStep{
		ID: step, Status: "fail", Message: message, Hint: keychainRecoveryHint,
	}, exitCode: 1}
}

func setupStepVerify(cfg config.Config) setupOutcome {
	fmt.Fprintln(os.Stderr, "setup step 3/4: verify auth with API")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	err := (app.Runtime{}).VerifyAuth(ctx, cfg)
	cancel()
	if errors.Is(err, authn.ErrCredentialUnavailable) {
		return setupSessionUnavailable("verify", err.Error())
	}
	if err != nil {
		hint := "run `pocketcastsctl auth login` or import a browser session"
		if app.KindOf(err) == app.KindTransient {
			hint = "retry `pocketcastsctl auth verify` after checking network"
		} else if app.KindOf(err) == app.KindUnauthorized && environmentTokenActive() {
			hint = rejectedEnvironmentHint
		}
		return setupOutcome{step: setupStep{
			ID:      "verify",
			Status:  "fail",
			Message: strings.TrimSpace(err.Error()),
			Hint:    hint,
		}, exitCode: 1}
	}
	return setupOutcome{step: setupStep{ID: "verify", Status: "ok", Message: "auth accepted by API"}}
}

func renderSetupOutput(report setupReport, opts setupOptions, exitCode int) int {
	if opts.jsonOut {
		if err := printJSON(report); err != nil {
			errf("failed to render setup JSON: %v\n", err)
			return 1
		}
		return exitCode
	}
	if opts.plainOut {
		fmt.Printf("status\t%s\n", report.Status)
		fmt.Printf("mode\t%s\n", report.Mode)
		fmt.Printf("command\t%s\n", report.Command)
		if report.APIVerified != nil {
			fmt.Printf("api_verified\t%t\n", *report.APIVerified)
		}
		for i, step := range report.Steps {
			fmt.Printf("step_%d_id\t%s\n", i+1, step.ID)
			fmt.Printf("step_%d_status\t%s\n", i+1, step.Status)
			fmt.Printf("step_%d_message\t%s\n", i+1, step.Message)
			if strings.TrimSpace(step.Hint) != "" {
				fmt.Printf("step_%d_hint\t%s\n", i+1, step.Hint)
			}
		}
		if strings.TrimSpace(report.Error) != "" {
			fmt.Printf("error\t%s\n", report.Error)
		}
		for i, n := range report.Next {
			fmt.Printf("next_%d\t%s\n", i+1, n)
		}
		return exitCode
	}
	if exitCode == 0 {
		if report.APIVerified != nil && *report.APIVerified {
			fmt.Println("API session verified.")
		} else if report.Command == "run" || (report.Command == "auth" && len(report.Next) > 0) {
			fmt.Println("Setup incomplete. Sign-in is required.")
			fmt.Println("Run pocketcastsctl setup in a terminal.")
			fmt.Println("For unattended sign-in, see pocketcastsctl help auth login.")
			fmt.Println("Check the session with pocketcastsctl auth verify --json.")
			return 0
		}
		for _, n := range report.Next {
			fmt.Println("Next:", n)
		}
	} else {
		if len(report.Steps) == 0 || !report.Steps[len(report.Steps)-1].errorPrinted {
			fmt.Fprintf(os.Stderr, "setup: %s\n", strings.TrimSpace(report.Error))
		}
		lastHint := ""
		for i := len(report.Steps) - 1; i >= 0; i-- {
			if strings.TrimSpace(report.Steps[i].Hint) != "" {
				lastHint = report.Steps[i].Hint
				break
			}
		}
		if lastHint != "" {
			fmt.Fprintln(os.Stderr, "next:", lastHint)
		}
	}
	return exitCode
}
