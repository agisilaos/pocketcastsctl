package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"golang.org/x/term"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

const sessionReplacementForceHelp = "skip account confirmation for a saved API session or legacy credential; cannot override " + config.EnvAccessToken

var errEnvironmentOverrideActive = errors.New(config.EnvAccessToken + " is the active credential source; unset it before replacing the API session (--force cannot override an environment credential)")

const rejectedEnvironmentHint = app.RejectedEnvironmentHint
const keychainRecoveryHint = "restore Keychain access or run `pocketcastsctl auth logout` before retrying"

const authOutputRecoveryHint = "Check auth status before retrying."
const credentialRetryHint = "retry `pocketcastsctl auth status`"
const headerConflictHint = "keep only one Authorization value in api_headers or remove the legacy headers"

func credentialRecoveryHint(err error, fallback string) string {
	if _, conflict := errors.AsType[*authutil.ConflictingAuthorizationError](err); conflict {
		return headerConflictHint
	}
	if errors.Is(err, authn.ErrCredentialUnavailable) {
		return keychainRecoveryHint
	}
	return fallback
}

func environmentTokenActive() bool {
	return authutil.ConfiguredSource(config.Config{}) == authutil.SourceEnvironment
}

// Guided setup must distinguish failed sign-in from lost confirmation
// after the session is already installed.
type signInOutcome struct {
	exitCode        int
	sessionSaved    bool
	offerEmailLogin bool
}

type authOutputMode uint8

const (
	authOutputHuman authOutputMode = iota
	authOutputPlain
	authOutputJSON
)

func (mode authOutputMode) reportFormat() string {
	return reportFormat(mode == authOutputJSON, mode == authOutputPlain)
}

func (cli invocation) parseAuthFlags(fs *flag.FlagSet, args []string) (mode authOutputMode, ok bool, code int) {
	jsonOutput := fs.Bool("json", false, "output JSON")
	plain := fs.Bool("plain", false, "plain line-oriented output")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return authOutputHuman, false, code
	}
	switch {
	case *jsonOutput && *plain:
		return authOutputHuman, false, cli.renderAuthCommandError(fs.Name(), "auth.usage.output", errors.New("use only one of --json or --plain"), authOutputHuman, 2)
	case *jsonOutput:
		mode = authOutputJSON
	case *plain:
		mode = authOutputPlain
	}
	if fs.NArg() != 0 {
		usage := "usage: " + usageText[fs.Name()]
		if fs.Name() == "auth status" || fs.Name() == "auth verify" {
			cli.errln(usage)
			return mode, false, 2
		}
		return mode, false, cli.renderAuthCommandError(fs.Name(), "auth.usage", errors.New(usage), mode, 2)
	}
	return mode, true, 0
}

func (cli invocation) newAuthenticatedClient(cfg config.Config) *pocketcasts.Client {
	cli.warnLegacyCredential(cfg)
	return cli.newQueueClient(cfg)
}

func (cli invocation) newQueueClient(cfg config.Config) *pocketcasts.Client {
	client, _ := authn.NewPocketCastsClient(cfg, authn.ManagerOptions{Store: cli.credentialStoreFactory()})
	return client
}

func (cli invocation) newAuthManager(cfg config.Config) *authn.Manager {
	return authn.NewManager(cfg, authn.ManagerOptions{Store: cli.credentialStoreFactory()})
}

func (cli commandHost) warnLegacyCredential(cfg config.Config) {
	if authutil.ConfiguredSource(cfg) == authutil.SourceLegacy {
		fmt.Fprintln(cli.stderr, "warning: plaintext api_headers.Authorization is deprecated; run `pocketcastsctl auth login` or `pocketcastsctl auth import-browser`")
	}
}

func (cli commandHost) promptSignIn(reader *bufio.Reader, prompt, retry string, valid func(string) bool) (string, bool) {
	out := cli.checkedStderr()
	for {
		fmt.Fprint(out, prompt)
		if out.err != nil {
			return "", false
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			fmt.Fprintln(cli.stderr)
			return "", false
		}
		choice := strings.ToLower(strings.TrimSpace(line))
		if valid(choice) {
			return choice, true
		}
		fmt.Fprintln(out, retry)
	}
}

func (cli commandHost) promptSecret(prompt string) (string, error) {
	if !cli.stdinIsTTY() {
		return "", fmt.Errorf("cannot prompt because stdin is not a terminal")
	}
	if _, err := fmt.Fprint(cli.checkedStderr(), prompt); err != nil {
		return "", fmt.Errorf("write password prompt: %w", err)
	}
	raw, err := term.ReadPassword(terminalFD(cli.stdin))
	fmt.Fprintln(cli.stderr)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (cli invocation) sessionReplacementPreflight(cfg config.Config) (authn.ResolvedSession, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	session, err := cli.newAuthManager(cfg).Snapshot(ctx)
	if errors.Is(err, authn.ErrNotConfigured) {
		return authn.ResolvedSession{Source: authn.SourceNone}, nil
	}
	if err != nil {
		if !errors.Is(err, authn.ErrCredentialUnavailable) {
			return authn.ResolvedSession{Source: authn.SourceNone}, fmt.Errorf("resolve active API session: %w", err)
		}
		return authn.ResolvedSession{Source: authn.SourceNone}, fmt.Errorf("resolve active API session: %w; %s", err, keychainRecoveryHint)
	}
	if session.Source == authn.SourceEnvironment {
		return authn.ResolvedSession{Source: authn.SourceNone}, errEnvironmentOverrideActive
	}
	return session, nil
}

func (cli commandHost) renderSessionReplacementPreflightError(command string, err error, mode authOutputMode) int {
	if errors.Is(err, errEnvironmentOverrideActive) {
		return cli.renderAuthCommandError(command, "auth.source.environment_override", err, mode, 2)
	}
	return cli.renderAuthCommandError(command, "auth.session.resolve_failed", err, mode, 1)
}

func (cli commandHost) confirmSessionReplacement(current authn.ResolvedSession, candidate authn.Session, force, interactive bool) (prompted bool, err error) {
	if current.Source == authn.SourceNone || current.Source == "" || !authn.NeedsAccountConfirmation(current.AccountID, current.Email, candidate) {
		return false, nil
	}
	if force {
		return false, nil
	}
	if !interactive || !cli.stdinIsTTY() {
		return false, fmt.Errorf("replacing an API session with a different or unknown account requires --force in non-interactive mode")
	}
	if _, err := fmt.Fprint(cli.checkedStderr(), "Replace the active Pocket Casts account session? [y/N]: "); err != nil {
		return false, fmt.Errorf("write replacement prompt: %w", err)
	}
	line, err := bufio.NewReader(cli.stdin).ReadString('\n')
	if err != nil {
		return true, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer != "y" && answer != "yes" {
		return true, errors.New("API session replacement canceled")
	}
	return true, nil
}

type authErrorReport struct {
	Code               string                    `json:"code"`
	Command            string                    `json:"command"`
	Error              string                    `json:"error"`
	PersistenceOutcome *authn.PersistenceOutcome `json:"persistence_outcome,omitempty"`
	Status             string                    `json:"status"`
}

func (cli commandHost) renderAuthCommandError(command, code string, err error, mode authOutputMode, exitCode int) int {
	message := strings.TrimSpace(err.Error())
	partial, applied := errors.AsType[*authn.PartialPersistenceError](err)
	var writeErr error
	switch mode {
	case authOutputJSON:
		result := authErrorReport{Code: code, Command: command, Error: message, Status: "error"}
		if applied {
			result.PersistenceOutcome = &partial.Outcome
		}
		writeErr = cli.printJSON(result)
	case authOutputPlain:
		out := cli.checkedStdout()
		fmt.Fprintln(out, "status\terror")
		fmt.Fprintf(out, "command\t%s\n", command)
		fmt.Fprintf(out, "code\t%s\n", code)
		fmt.Fprintf(out, "error\t%s\n", plainQueueField(message))
		if applied {
			fmt.Fprintf(out, "persistence_outcome\t%s\n", partial.Outcome)
		}
		writeErr = out.err
	default:
		fmt.Fprintf(cli.stderr, "%s: %s\n", command, message)
		return exitCode
	}
	if writeErr != nil {
		format := mode.reportFormat()
		if applied {
			cli.errf("%s: %s (%s), failed to write %s: %v. %s\n", command, code, partial.Outcome, format, writeErr, authOutputRecoveryHint)
		} else {
			cli.errf("%s: %s, failed to write %s: %v\n", command, code, format, writeErr)
		}
	}
	return exitCode
}

func (cli commandHost) authSuccessStatus(command string, mode authOutputMode, err error) int {
	if err != nil {
		cli.errf("%s succeeded, but writing %s failed: %v. %s\n", command, mode.reportFormat(), err, authOutputRecoveryHint)
		return 1
	}
	return 0
}

type authSuccessReport struct {
	Browser   string `json:"browser,omitempty"`
	Command   string `json:"command"`
	Email     string `json:"email,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Method    string `json:"method"`
	Profile   string `json:"profile,omitempty"`
	Scope     string `json:"scope"`
	Status    string `json:"status"`
}

func (cli commandHost) renderAuthSuccess(command string, session authn.SessionMetadata, source, profile string, mode authOutputMode) int {
	switch mode {
	case authOutputJSON:
		result := authSuccessReport{
			Browser: source, Command: command, Email: session.Email,
			Method: session.Method, Profile: profile, Scope: session.Scope, Status: "ok",
		}
		if session.ExpiresAt > 0 {
			result.ExpiresAt = session.ExpiresAt
		}
		return cli.authSuccessStatus(command, mode, cli.printJSON(result))
	case authOutputPlain:
		out := cli.checkedStdout()
		fmt.Fprintln(out, "status\tok")
		fmt.Fprintf(out, "command\t%s\n", command)
		fmt.Fprintf(out, "method\t%s\n", plainQueueField(session.Method))
		fmt.Fprintf(out, "scope\t%s\n", plainQueueField(session.Scope))
		if source != "" {
			fmt.Fprintf(out, "browser\t%s\n", plainQueueField(source))
		}
		if profile != "" {
			fmt.Fprintf(out, "profile\t%s\n", plainQueueField(profile))
		}
		return cli.authSuccessStatus(command, mode, out.err)
	default:
		out := cli.checkedStdout()
		switch command {
		case "auth login":
			fmt.Fprintln(out, "Signed in to the CLI.\nWeb Player sign-in is unchanged.")
		case "auth import-browser":
			fmt.Fprintf(out, "Signed in to the CLI using %s.\nYour Web Player browser setting is unchanged.\n", browserLabel(source))
		case "auth refresh":
			fmt.Fprintln(out, "Saved session refreshed.")
		}
		return cli.authSuccessStatus(command, mode, out.err)
	}
}

// Validation can rotate the candidate. Render only what installation saved.
func (cli invocation) installSession(ctx context.Context, cfg config.Config, api *authn.API, candidate authn.Session) (authn.SessionMetadata, error) {
	updated, err := authn.Install(ctx, cfg, cli.credentialStoreFactory(), api, candidate)
	if err != nil {
		return authn.SessionMetadata{}, err
	}
	saved := updated.Auth
	return authn.SessionMetadata{
		AccountID: saved.AccountID, Email: saved.Email, Method: saved.Method,
		Scope: saved.Scope, ExpiresAt: saved.ExpiresAt,
	}, nil
}
