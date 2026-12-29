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
	var tokenExpiryText string
	tokenExpiryLevel := "OK"
	if exp > 0 {
		switch {
		case remaining <= 0:
			tokenExpiryLevel = "WARN"
			tokenExpiryText = "expired"
		case remaining < 3600:
			tokenExpiryText = fmt.Sprintf("expiring soon (%dm)", remaining/60)
		default:
			tokenExpiryText = fmt.Sprintf("valid (~%dh remaining)", remaining/3600)
		}
	}

	out := cli.checkedStdout()
	fmt.Fprintln(out, "auth status: WARN")
	switch {
	case authHeader:
		fmt.Fprintln(out, "[OK] authorization: configured")
		fmt.Fprintf(out, "[OK] credential_source: %s\n", session.Source)
		if session.Method != "" {
			fmt.Fprintf(out, "[OK] method: %s\n", displayField(session.Method))
		}
		if session.Scope != "" {
			fmt.Fprintf(out, "[OK] scope: %s\n", displayField(session.Scope))
		}
		if session.Email != "" {
			fmt.Fprintf(out, "[OK] account: %s\n", displayField(session.Email))
		} else if session.AccountID != "" {
			fmt.Fprintf(out, "[OK] account: %s\n", displayField(session.AccountID))
		}
		fmt.Fprintln(out, "[WARN] authorization validity: not verified (run `pocketcastsctl doctor`)")
		if tokenExpiryText != "" {
			fmt.Fprintf(out, "[%s] token_expiry: %s\n", tokenExpiryLevel, tokenExpiryText)
		} else {
			fmt.Fprintln(out, "[WARN] token_expiry: unknown (token is not a JWT or has no exp claim)")
		}
	case missingOnly:
		fmt.Fprintln(out, "[WARN] authorization: missing")
		fmt.Fprintln(out, "      next: pocketcastsctl auth login")
		fmt.Fprintln(out, "      next: pocketcastsctl auth import-browser --browser dia")
	default:
		fmt.Fprintln(out, "[WARN] authorization: unavailable")
		fmt.Fprintf(out, "[WARN] credential_source: %s\n", displayField(loadErr.Error()))
		fmt.Fprintln(out, "      next:", credentialRecoveryHint(loadErr, credentialRetryHint))
	}
	fmt.Fprintf(out, "[OK] api_headers_count: %v\n", count)
	fmt.Fprintf(out, "[OK] browser: %v\n", displayField(cfg.Browser))
	fmt.Fprintf(out, "[OK] url_contains: %v\n", displayField(cfg.URLContains))
	fmt.Fprintf(out, "[OK] config_path: %v\n", displayField(path))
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
		fmt.Fprintln(cli.stdout, "auth verify: OK")
		fmt.Fprintln(cli.stdout, "[OK] authorization: accepted by API")
		return
	}

	switch app.KindOf(err) {
	case app.KindUnauthorized:
		fmt.Fprintln(cli.stdout, "auth verify: FAIL")
		if errors.Is(err, authn.ErrNotConfigured) {
			fmt.Fprintln(cli.stdout, "[FAIL] authorization: missing")
		} else {
			fmt.Fprintln(cli.stdout, "[FAIL] authorization: rejected by API (401 Unauthorized)")
		}
		if environmentTokenActive() {
			fmt.Fprintln(cli.stdout, "next:", rejectedEnvironmentHint)
			return
		}
		fmt.Fprintln(cli.stdout, "next: pocketcastsctl auth login")
		fmt.Fprintln(cli.stdout, "next: pocketcastsctl auth import-browser --browser dia")
		return
	case app.KindTransient:
		fmt.Fprintln(cli.stdout, "auth verify: WARN")
		fmt.Fprintf(cli.stdout, "[WARN] authorization: unable to verify now (%v)\n", err)
		fmt.Fprintln(cli.stdout, "next:", credentialRecoveryHint(err, "retry `pocketcastsctl auth verify`"))
		return
	default:
		fmt.Fprintln(cli.stdout, "auth verify: FAIL")
		fmt.Fprintf(cli.stdout, "[FAIL] authorization: %v\n", err)
		fmt.Fprintln(cli.stdout, "next: pocketcastsctl auth login")
		return
	}
}
