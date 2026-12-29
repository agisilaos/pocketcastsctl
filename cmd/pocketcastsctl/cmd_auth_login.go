package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthLogin(args []string, cfg config.Config) signInOutcome {
	fs := cli.commandFlags("auth login")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), authLoginHelpText())
		fs.PrintDefaults()
	}
	email := fs.String("email", "", "Pocket Casts account email")
	passwordStdin := fs.Bool("password-stdin", false, "read the password from stdin")
	force := fs.Bool("force", false, sessionReplacementForceHelp)
	noInput := fs.Bool("no-input", false, "disable prompts")
	mode, ok, code := cli.parseAuthFlags(fs, args)
	if !ok {
		return signInOutcome{exitCode: code}
	}
	fail := func(code string, err error, exitCode int) signInOutcome {
		return signInOutcome{exitCode: cli.renderAuthCommandError("auth login", code, err, mode, exitCode)}
	}
	interactive := !*noInput && mode == authOutputHuman && cli.stdinIsTTY()
	loginEmail := strings.ToLower(strings.TrimSpace(*email))
	if loginEmail == "" && !interactive {
		return fail("auth.input.email_missing", errors.New("email is required; pass --email in non-interactive mode"), 2)
	}
	if !*passwordStdin && !interactive {
		return fail("auth.input.password_missing", errors.New("password is required; pipe it with --password-stdin in non-interactive mode"), 2)
	}
	if err := config.ValidateAuthUpdate(cfg.APIBaseURL); err != nil {
		return fail("auth.session.persist_blocked", err, 1)
	}

	current, preflightErr := cli.sessionReplacementPreflight(cfg)
	if preflightErr != nil {
		return signInOutcome{exitCode: cli.renderSessionReplacementPreflightError("auth login", preflightErr, mode)}
	}

	if loginEmail == "" {
		var ok bool
		loginEmail, ok = cli.promptLoginEmail()
		if !ok {
			return fail("auth.input.email_missing", errors.New("sign-in canceled"), 2)
		}
	}

	var password string
	var err error
	if *passwordStdin {
		raw, readErr := io.ReadAll(io.LimitReader(cli.stdin, 64<<10))
		err = readErr
		password = strings.TrimRight(string(raw), "\r\n")
	} else {
		password, err = cli.promptSecret("Pocket Casts password (hidden): ")
	}
	if err != nil {
		return fail("auth.input.password_read", err, 1)
	}
	if password == "" {
		return fail("auth.input.password_empty", errors.New("password cannot be empty"), 2)
	}

	const timeout = 20 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	api := authn.NewAPI(cfg.APIBaseURL, nil)
	candidate, err := api.Login(ctx, loginEmail, password)
	if err != nil {
		if interactive && authutil.IsUnauthorizedError(err) {
			err = errors.New("Pocket Casts rejected the email or password (HTTP 401).")
		}
		return fail("auth.login.failed", err, 1)
	}
	prompted, err := cli.confirmSessionReplacement(current, candidate, *force, interactive)
	if err != nil {
		return fail("auth.account.replace_required", err, 2)
	}
	if prompted {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()
	}
	installed, err := cli.installSession(ctx, cfg, api, candidate)
	if err != nil {
		return fail("auth.session.install_failed", err, 1)
	}
	return signInOutcome{exitCode: cli.renderAuthSuccess("auth login", installed, "", "", mode), sessionSaved: true}
}

func (cli commandHost) promptLoginEmail() (string, bool) {
	return cli.promptSignIn(bufio.NewReader(cli.stdin), "Pocket Casts email: ",
		"Enter your Pocket Casts email, for example name@example.com.", func(email string) bool {
			local, domain, ok := strings.Cut(email, "@")
			return ok && local != "" && domain != "" && !strings.Contains(domain, "@") &&
				!strings.ContainsAny(email, " \t\r")
		})
}
