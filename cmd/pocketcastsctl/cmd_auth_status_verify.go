package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

type authStatusReport struct {
	AccountID             string  `json:"account_id,omitempty"`
	APIHeadersCount       int     `json:"api_headers_count"`
	AuthorizationPresent  bool    `json:"authorization_present"`
	AuthorizationVerified bool    `json:"authorization_verified"`
	Browser               string  `json:"browser"`
	ConfigPath            string  `json:"config_path"`
	Email                 string  `json:"email,omitempty"`
	Error                 *string `json:"error,omitempty"`
	Method                string  `json:"method,omitempty"`
	Scope                 string  `json:"scope,omitempty"`
	Source                string  `json:"source"`
	TokenExpiryKnown      bool    `json:"token_expiry_known"`
	TokenExpiryUnix       int64   `json:"token_expiry_unix,omitempty"`
	TokenSecondsRemaining *int64  `json:"token_seconds_remaining,omitempty"`
	URLContains           string  `json:"url_contains"`
}

func (cli invocation) runAuthStatus(args []string, cfg config.Config) int {
	fs := cli.commandFlags("auth status")
	mode, ok, code := cli.parseAuthFlags(fs, args)
	if !ok {
		return code
	}

	count := 0
	for _, v := range cfg.APIHeaders {
		if strings.TrimSpace(v) != "" {
			count++
		}
	}
	manager := cli.newAuthManager(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	session, loadErr := manager.Snapshot(ctx)
	cancel()
	authHeader := loadErr == nil

	path := redactUserPath(config.Path())
	missingOnly := errors.Is(loadErr, authn.ErrNotConfigured)
	exp := session.ExpiresAt
	var remaining int64
	if exp > 0 {
		remaining = exp - time.Now().Unix()
	}

	if mode != authOutputHuman {
		status := authStatusReport{
			AccountID: session.AccountID, APIHeadersCount: count, AuthorizationPresent: authHeader,
			Browser: cfg.Browser, ConfigPath: path, Email: session.Email,
			Method: session.Method, Scope: session.Scope, Source: string(session.Source), URLContains: cfg.URLContains,
		}
		if loadErr != nil && !missingOnly {
			status.Error = new(loadErr.Error())
		}
		if exp > 0 {
			status.TokenExpiryKnown = true
			status.TokenExpiryUnix = exp
			status.TokenSecondsRemaining = &remaining
		}
		if mode == authOutputJSON {
			return cli.renderJSON("auth status", status)
		}
		return cli.plainAuthStatus(status)
	}
	out := cli.checkedStdout()
	switch {
	case authHeader:
		account := session.Email
		if account == "" {
			account = session.AccountID
		}
		if account != "" {
			fmt.Fprintln(out, "Saved account:", displayField(account))
		}
		source := string(session.Source)
		switch session.Source {
		case authn.SourceKeychain:
			source = "Keychain"
		case authn.SourceEnvironment:
			source = config.EnvAccessToken
		case authn.SourceLegacy:
			source = "Legacy config"
		}
		if session.Method != "" {
			source += " (" + displayField(session.Method) + ")"
		}
		fmt.Fprintln(out, "Credentials:", source)
		switch {
		case exp <= 0:
			fmt.Fprintln(out, "Expiry: unknown")
		case remaining <= 0:
			fmt.Fprintln(out, "Expiry: expired")
		case remaining < 3600:
			fmt.Fprintf(out, "Expiry: expiring soon (%dm)\n", remaining/60)
		default:
			fmt.Fprintf(out, "Expiry: about %dh remaining\n", remaining/3600)
		}
		fmt.Fprintln(out, "API access: unchecked. Run pocketcastsctl auth verify.")
	case missingOnly:
		fmt.Fprintln(out, "No CLI session. Run pocketcastsctl auth login.")
		fmt.Fprintln(out, "Browser import options: pocketcastsctl help auth import-browser")
	default:
		fmt.Fprintln(out, "Credentials unavailable:", displayField(loadErr.Error()))
		fmt.Fprintln(out, credentialRecoveryHint(loadErr, credentialRetryHint))
	}
	return cli.outputStatus(fs.Name(), out.err)
}

func (cli commandHost) plainAuthStatus(status authStatusReport) int {
	out := cli.checkedStdout()
	fmt.Fprintf(out, "config_path\t%s\napi_headers_count\t%d\n", plainQueueField(status.ConfigPath), status.APIHeadersCount)
	fmt.Fprintf(out, "authorization_present\t%t\nauthorization_verified\t%t\ntoken_expiry_known\t%t\n", status.AuthorizationPresent, status.AuthorizationVerified, status.TokenExpiryKnown)
	fmt.Fprintf(out, "source\t%s\nbrowser\t%s\nurl_contains\t%s\n", plainQueueField(status.Source), plainQueueField(status.Browser), plainQueueField(status.URLContains))
	for _, field := range [...]struct{ key, value string }{
		{"account_id", status.AccountID}, {"email", status.Email}, {"method", status.Method}, {"scope", status.Scope},
	} {
		if field.value != "" {
			fmt.Fprintf(out, "%s\t%s\n", field.key, plainQueueField(field.value))
		}
	}
	if status.Error != nil {
		fmt.Fprintf(out, "error\t%s\n", plainQueueField(*status.Error))
	}
	if status.TokenSecondsRemaining != nil {
		fmt.Fprintf(out, "token_expiry_unix\t%d\ntoken_seconds_remaining\t%d\n", status.TokenExpiryUnix, *status.TokenSecondsRemaining)
	}
	return cli.plainStatus("auth status", out.err)
}

func (cli invocation) runAuthVerify(args []string, cfg config.Config) int {
	fs := cli.commandFlags("auth verify")
	mode, ok, code := cli.parseAuthFlags(fs, args)
	if !ok {
		return code
	}
	cli.warnLegacyCredential(cfg)

	err := cli.appRuntime().VerifyAuth(context.Background(), cfg)

	partial, applied := errors.AsType[*authn.PartialPersistenceError](err)
	var writeErr error
	if mode == authOutputHuman {
		out := cli.checkedStdout()
		cli.stdout = out
		cli.printAuthVerification(err)
		writeErr = out.err
	} else {
		writeErr = cli.writeVerificationReport(mode, err, partial)
	}
	if writeErr != nil {
		format := mode.reportFormat()
		if applied {
			cli.errf("auth verify: %s, failed to write %s: %v. %s\n", partial.Outcome, format, writeErr, authOutputRecoveryHint)
		} else {
			cli.errf("auth verify: failed to write %s: %v\n", format, writeErr)
		}
		return 1
	}
	if err != nil {
		return 1
	}
	return 0
}

type verificationReport struct {
	Error              *string                   `json:"error,omitempty"`
	PersistenceOutcome *authn.PersistenceOutcome `json:"persistence_outcome,omitempty"`
	Status             string                    `json:"status"`
	Verified           bool                      `json:"verified"`
}

func (cli commandHost) writeVerificationReport(mode authOutputMode, err error, partial *authn.PartialPersistenceError) error {
	result := "fail"
	switch app.KindOf(err) {
	case "":
		result = "ok"
	case app.KindUnauthorized:
		result = "unauthorized"
	case app.KindTransient:
		result = "unverified"
	}
	var message string
	if err != nil {
		message = strings.TrimSpace(err.Error())
	}
	if mode == authOutputJSON {
		status := verificationReport{Status: result, Verified: result == "ok"}
		if partial != nil {
			status.PersistenceOutcome = &partial.Outcome
		}
		if err != nil {
			status.Error = &message
		}
		return cli.printJSON(status)
	}
	out := cli.checkedStdout()
	fmt.Fprintf(out, "verified\t%t\nstatus\t%s\n", result == "ok", result)
	if err != nil {
		fmt.Fprintf(out, "error\t%s\n", plainQueueField(message))
	}
	if partial != nil {
		fmt.Fprintf(out, "persistence_outcome\t%s\n", partial.Outcome)
	}
	return out.err
}

func (cli commandHost) printAuthVerification(err error) {
	if err == nil {
		fmt.Fprintln(cli.stdout, "Session verified.")
		return
	}

	switch app.KindOf(err) {
	case app.KindUnauthorized:
		if errors.Is(err, authn.ErrNotConfigured) {
			fmt.Fprintln(cli.stdout, "No CLI session.")
		} else {
			fmt.Fprintln(cli.stdout, "Session rejected (401 Unauthorized).")
		}
		if environmentTokenActive() {
			fmt.Fprintln(cli.stdout, "next:", rejectedEnvironmentHint)
			return
		}
		fmt.Fprintln(cli.stdout, "Sign in again: pocketcastsctl auth login")
		fmt.Fprintln(cli.stdout, "Browser import options: pocketcastsctl help auth import-browser")
		return
	case app.KindTransient:
		fmt.Fprintf(cli.stdout, "Could not verify the session right now (%v).\n", err)
		fmt.Fprintln(cli.stdout, "next:", credentialRecoveryHint(err, "retry `pocketcastsctl auth verify`"))
		return
	default:
		fmt.Fprintf(cli.stdout, "Session verification failed: %v\n", err)
		fmt.Fprintln(cli.stdout, "Sign in again: pocketcastsctl auth login")
		return
	}
}
