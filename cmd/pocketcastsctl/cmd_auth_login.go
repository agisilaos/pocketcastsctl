package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthLogin(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth login", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), authLoginHelpText())
		fs.PrintDefaults()
	}
	email := fs.String("email", "", "Pocket Casts account email")
	passwordStdin := fs.Bool("password-stdin", false, "read the password from stdin")
	force := fs.Bool("force", false, sessionReplacementForceHelp)
	noInput := fs.Bool("no-input", false, "disable prompts")
	var outputFlags authOutputFlags
	outputFlags.register(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	mode, code := outputFlags.resolveOrReport(cli.commandHost, "auth login")
	if code != 0 {
		return code
	}
	if fs.NArg() != 0 {
		return cli.renderAuthCommandError("auth login", "auth.usage", errors.New("usage: pocketcastsctl auth login [--email address] [--password-stdin] [--force] [--no-input] [--json|--plain]"), mode, 2)
	}
	interactive := !*noInput && mode == authOutputHuman && cli.stdinIsTTY()
	loginEmail := strings.ToLower(strings.TrimSpace(*email))
	if loginEmail == "" && !interactive {
		return cli.renderAuthCommandError("auth login", "auth.input.email_missing", errors.New("email is required; pass --email in non-interactive mode"), mode, 2)
	}
	if !*passwordStdin && !interactive {
		return cli.renderAuthCommandError("auth login", "auth.input.password_missing", errors.New("password is required; pipe it with --password-stdin in non-interactive mode"), mode, 2)
	}
	if err := config.ValidateAuthUpdate(cfg.APIBaseURL); err != nil {
		return cli.renderAuthCommandError("auth login", "auth.session.persist_blocked", err, mode, 1)
	}

	current, preflightErr := cli.sessionReplacementPreflight(cfg)
	if preflightErr != nil {
		return cli.renderSessionReplacementPreflightError("auth login", preflightErr, mode)
	}

	if loginEmail == "" {
		var ok bool
		loginEmail, ok = cli.promptLoginEmail()
		if !ok {
			return cli.renderAuthCommandError("auth login", "auth.input.email_missing", errors.New("sign-in canceled"), mode, 2)
		}
	}

	var password string
	var err error
	if *passwordStdin {
		raw, readErr := io.ReadAll(io.LimitReader(cli.stdin, 64<<10))
		err = readErr
		password = strings.TrimRight(string(raw), "\r\n")
	} else if interactive {
		password, err = cli.promptSecret("Pocket Casts password (hidden): ")
	}
	if err != nil {
		return cli.renderAuthCommandError("auth login", "auth.input.password_read", err, mode, 1)
	}
	if password == "" {
		return cli.renderAuthCommandError("auth login", "auth.input.password_empty", errors.New("password cannot be empty"), mode, 2)
	}

	const timeout = 20 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	api := authn.NewAPI(cfg.APIBaseURL, nil)
	candidate, err := api.Login(ctx, loginEmail, password)
	password = ""
	if err != nil {
		if interactive && authutil.IsUnauthorizedError(err) {
			err = errors.New("Pocket Casts rejected the email or password (HTTP 401).")
		}
		return cli.renderAuthCommandError("auth login", "auth.login.failed", err, mode, 1)
	}
	prompted, err := cli.confirmSessionReplacement(current, candidate, *force, interactive)
	if err != nil {
		return cli.renderAuthCommandError("auth login", "auth.account.replace_required", err, mode, 2)
	}
	if prompted {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()
	}
	installed, err := cli.installSession(ctx, cfg, api, candidate)
	if err != nil {
		return cli.renderAuthCommandError("auth login", "auth.session.install_failed", err, mode, 1)
	}
	return cli.renderAuthSuccess("auth login", installed, "", "", mode)
}

func (cli commandHost) promptLoginEmail() (string, bool) {
	return cli.promptSignIn(bufio.NewReader(cli.stdin), "Pocket Casts email: ",
		"Enter your Pocket Casts email, for example name@example.com.", func(email string) bool {
			local, domain, ok := strings.Cut(email, "@")
			return ok && local != "" && domain != "" && !strings.Contains(domain, "@") &&
				!strings.ContainsAny(email, " \t\r")
		})
}
