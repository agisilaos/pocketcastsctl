package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/authutil"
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

func (cli invocation) runSetup(args []string, cfg config.Config, loadConfig configLoader) int {
	subcmd := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "run", "check", "auth", "verify":
			subcmd = args[0]
			args = args[1:]
		default:
			fmt.Fprintf(cli.stderr, "unknown setup subcommand: %s\n", args[0])
			cli.suggestTopic("setup", args[0])
			fmt.Fprintln(cli.stderr, "usage: "+usageText["setup"])
			return 2
		}
	}

	fs := cli.commandFlags("setup")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), setupHelpText+"\nFlags:")
		fs.PrintDefaults()
	}
	jsonOut := fs.Bool("json", false, "output JSON onboarding report")
	plainOut := fs.Bool("plain", false, "plain key/value output")
	noInput := fs.Bool("no-input", false, "disable interactive prompts")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if *jsonOut && *plainOut {
		fmt.Fprintln(cli.stderr, "setup: use only one of --json or --plain")
		return 2
	}

	opts := setupOptions{
		jsonOut:  *jsonOut,
		plainOut: *plainOut,
		noInput:  *noInput || *jsonOut || *plainOut || !cli.stdinIsTTY(),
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
		return cli.renderSetupOutput(report, opts, code)
	}

	cfgNow := cfg
	switch subcmd {
	case "check":
		return finish(addStep(cli.setupStepCheck(cfgNow, subcmd)))
	case "auth":
		return finish(addStep(cli.setupStepAuth(cfgNow, opts)))
	case "verify":
		return finish(addStep(cli.setupStepVerify(cfgNow)))
	case "run":
		if code := addStep(cli.setupStepCheck(cfgNow, subcmd)); code != 0 {
			return finish(code)
		}
		auth := cli.setupStepAuth(cfgNow, opts)
		if code := addStep(auth); code != 0 {
			return finish(code)
		}
		reloaded, err := loadConfig()
		if err != nil {
			return finish(addStep(setupOutcome{
				step: setupStep{
					ID: "config", Status: "fail",
					Message: fmt.Sprintf("failed to reload config: %v", err),
					Hint:    fmt.Sprintf("run `%s` to locate the config file", cli.cliCommand("config path")),
				},
				exitCode: 1,
			}))
		}
		cfgNow = reloaded
		if err := cli.setupAuthStatus(cfgNow); err != nil {
			if !errors.Is(err, authn.ErrNotConfigured) {
				return finish(addStep(setupSessionUnavailable("config", err)))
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
		if code := addStep(cli.setupStepVerify(cfgNow)); code != 0 {
			return finish(code)
		}
		fmt.Fprintln(cli.stderr, "setup step 4/4: ready")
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

func (cli invocation) setupStepCheck(cfg config.Config, command string) setupOutcome {
	fmt.Fprintln(cli.stderr, "setup step 1/4: run quick environment checks")
	checks, _ := cli.collectDoctorChecks(cfg, false)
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
			"doctor.browser.dia_javascript_disabled", "doctor.browser.dia_not_running", "doctor.browser.dia_unknown":
			webIssues = append(webIssues, check.Message)
			webFailed = webFailed || check.Status == "fail"
		case "doctor.config.missing":
			notices = append(notices, "Using default settings.")
		case "doctor.picker.fzf_missing":
			notices = append(notices, "Using the basic picker without fzf.")
		case "doctor.auth.session_unavailable", "doctor.auth.conflicting_headers", "doctor.auth.lookup_interrupted":
			return setupOutcome{step: setupStep{ID: "check", Status: "fail", Message: check.Message, Hint: check.Hint}, exitCode: 1}
		case "doctor.auth.session_missing":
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
		fmt.Fprintln(cli.stderr, "setup:", message)
		return setupOutcome{step: setupStep{ID: "check", Status: "warn", Message: message, Hint: hint}}
	}
	fmt.Fprintln(cli.stderr, "setup: quick checks passed")
	return setupOutcome{step: setupStep{ID: "check", Status: "ok", Message: "quick checks passed"}}
}

func (cli invocation) setupStepAuth(cfg config.Config, opts setupOptions) setupOutcome {
	fmt.Fprintln(cli.stderr, "setup step 2/4: ensure auth is configured")
	if err := cli.setupAuthStatus(cfg); err == nil {
		return setupOutcome{step: setupStep{ID: "auth", Status: "ok", Message: "auth configured"}}
	} else if !errors.Is(err, authn.ErrNotConfigured) {
		return setupSessionUnavailable("auth", err)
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
	menu := cli.checkedStderr()
	fmt.Fprintln(menu, "How would you like to sign in?")
	fmt.Fprintln(menu, "  1. Use your Pocket Casts email and password")
	fmt.Fprintln(menu, "  2. Import a signed-in session from Chrome, Dia or Safari")
	if menu.err != nil {
		return setupOutcome{step: setupStep{ID: "auth", Status: "fail", Message: fmt.Sprintf("write sign-in menu: %v", menu.err)}, exitCode: 1}
	}
	canceled := setupOutcome{step: setupStep{
		ID: "auth", Status: "fail", Message: "sign-in canceled",
		Hint: "run `pocketcastsctl setup` in a terminal",
	}, exitCode: 2}
	reader := bufio.NewReader(cli.stdin)
	answer, ok := cli.promptSignIn(reader, "Method [1]: ", "Choose 1 or 2.", func(s string) bool {
		return s == "" || s == "1" || s == "2"
	})
	if !ok {
		return canceled
	}
	if answer == "" || answer == "1" {
		return cli.setupEmailLogin(cfg, "")
	}
	browser, ok := cli.promptSignIn(reader, "Browser (chrome, dia or safari): ",
		"Choose chrome, dia or safari to import a session.", authn.SupportedBrowser)
	if !ok {
		return canceled
	}
	outcome := cli.runAuthImportBrowserWithOptions(cfg, authImportBrowserOptions{browser: browser, setupReader: reader})
	if outcome.exitCode != 0 {
		if outcome.sessionSaved {
			return setupConfirmationFailure()
		}
		retry := fmt.Sprintf("`pocketcastsctl auth import-browser --browser %s`", browser)
		if outcome.offerEmailLogin && cli.offerEmailLogin(reader) {
			return cli.setupEmailLogin(cfg, retry)
		}
		return setupOutcome{step: setupStep{
			ID:      "auth",
			Status:  "fail",
			Message: "browser session import failed",
			Hint:    "run " + retry,
		}, exitCode: outcome.exitCode}
	}
	return setupOutcome{step: setupStep{ID: "auth", Status: "ok", Message: "browser session imported"}}
}

func (cli commandHost) offerEmailLogin(reader *bufio.Reader) bool {
	answer, ok := cli.promptSignIn(reader, "Sign in with email and password instead? [y/N]: ",
		"Choose yes or no.", func(s string) bool {
			return s == "" || s == "y" || s == "yes" || s == "n" || s == "no"
		})
	return ok && (answer == "y" || answer == "yes")
}

func (cli invocation) setupEmailLogin(cfg config.Config, browserRetry string) setupOutcome {
	outcome := cli.runAuthLogin(nil, cfg)
	if outcome.exitCode != 0 {
		if outcome.sessionSaved {
			return setupConfirmationFailure()
		}
		hint := "run `pocketcastsctl auth login`"
		if browserRetry != "" {
			hint += " or retry " + browserRetry
		}
		return setupOutcome{step: setupStep{
			ID: "auth", Status: "fail", Message: "terminal login failed", Hint: hint, errorPrinted: true,
		}, exitCode: outcome.exitCode}
	}
	return setupOutcome{step: setupStep{ID: "auth", Status: "ok", Message: "terminal login complete"}}
}

func setupConfirmationFailure() setupOutcome {
	return setupOutcome{step: setupStep{ID: "auth", Status: "fail", Message: "session saved but confirmation could not be written", errorPrinted: true}, exitCode: 1}
}

func (cli invocation) setupAuthStatus(cfg config.Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := cli.newAuthManager(cfg).Snapshot(ctx)
	return err
}

func setupSessionUnavailable(step string, err error) setupOutcome {
	return setupOutcome{step: setupStep{
		ID: step, Status: "fail", Message: err.Error(), Hint: credentialRecoveryHint(err, credentialRetryHint),
	}, exitCode: 1}
}

func (cli invocation) setupStepVerify(cfg config.Config) setupOutcome {
	fmt.Fprintln(cli.stderr, "setup step 3/4: verify auth with API")
	err := cli.appRuntime().VerifyAuth(context.Background(), cfg)
	if _, conflict := errors.AsType[*authutil.ConflictingAuthorizationError](err); conflict || errors.Is(err, authn.ErrCredentialUnavailable) {
		return setupSessionUnavailable("verify", err)
	}
	if err != nil {
		hint := "run `pocketcastsctl auth login` or import a browser session"
		if _, partial := errors.AsType[*authn.PartialPersistenceError](err); partial {
			hint = authOutputRecoveryHint
		} else if app.KindOf(err) == app.KindTransient {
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

func (cli commandHost) renderSetupOutput(report setupReport, opts setupOptions, exitCode int) int {
	var writeErr error
	if opts.jsonOut {
		writeErr = cli.printJSON(report)
	} else if opts.plainOut {
		writeErr = cli.printSetupPlain(report)
	} else {
		out := cli.checkedStdout()
		cli.stdout = out
		cli.printSetupHuman(report, exitCode)
		writeErr = out.err
	}
	if writeErr != nil {
		format := reportFormat(opts.jsonOut, opts.plainOut)
		cli.errf("setup: failed to write %s: %v\n", format, writeErr)
		// Verification can refresh saved credentials before output fails.
		for _, step := range report.Steps {
			if step.ID == "verify" {
				cli.errln(authOutputRecoveryHint)
				break
			}
		}
		return 1
	}
	return exitCode
}

func (cli commandHost) printSetupHuman(report setupReport, exitCode int) {
	if exitCode == 0 {
		if report.APIVerified != nil && *report.APIVerified {
			fmt.Fprintln(cli.stdout, "API session verified.")
		} else if report.Command == "run" || (report.Command == "auth" && len(report.Next) > 0) {
			fmt.Fprintln(cli.stdout, "Setup incomplete. Sign-in is required.")
			fmt.Fprintln(cli.stdout, "Run pocketcastsctl setup in a terminal.")
			fmt.Fprintln(cli.stdout, "For unattended sign-in, see pocketcastsctl help auth login.")
			fmt.Fprintln(cli.stdout, "Check the session with pocketcastsctl auth verify --json.")
			return
		}
		for _, n := range report.Next {
			fmt.Fprintln(cli.stdout, "Next:", n)
		}
	} else {
		last := report.Steps[len(report.Steps)-1]
		if !last.errorPrinted {
			fmt.Fprintf(cli.stderr, "setup: %s\n", displayField(strings.TrimSpace(report.Error)))
		}
		if strings.TrimSpace(last.Hint) != "" {
			fmt.Fprintln(cli.stderr, "next:", displayField(last.Hint))
		}
	}
}

func (cli commandHost) printSetupPlain(report setupReport) error {
	out := cli.checkedStdout()
	fmt.Fprintf(out, "status\t%s\n", report.Status)
	fmt.Fprintf(out, "mode\t%s\n", report.Mode)
	fmt.Fprintf(out, "command\t%s\n", report.Command)
	if report.APIVerified != nil {
		fmt.Fprintf(out, "api_verified\t%t\n", *report.APIVerified)
	}
	for i, step := range report.Steps {
		fmt.Fprintf(out, "step_%d_id\t%s\n", i+1, step.ID)
		fmt.Fprintf(out, "step_%d_status\t%s\n", i+1, step.Status)
		fmt.Fprintf(out, "step_%d_message\t%s\n", i+1, plainQueueField(step.Message))
		if strings.TrimSpace(step.Hint) != "" {
			fmt.Fprintf(out, "step_%d_hint\t%s\n", i+1, plainQueueField(step.Hint))
		}
	}
	if strings.TrimSpace(report.Error) != "" {
		fmt.Fprintf(out, "error\t%s\n", plainQueueField(report.Error))
	}
	for i, n := range report.Next {
		fmt.Fprintf(out, "next_%d\t%s\n", i+1, plainQueueField(n))
	}
	return out.err
}
