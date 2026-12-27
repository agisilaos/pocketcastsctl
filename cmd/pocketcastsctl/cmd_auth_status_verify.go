package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthStatus(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth status", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	var outputFlags authOutputFlags
	outputFlags.register(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	mode, code := outputFlags.resolveOrReport(cli.commandHost, "auth status")
	if code != 0 {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0, "usage: pocketcastsctl auth status [--json|--plain]"); !ok {
		return code
	}

	headers := cfg.APIHeaders
	if headers == nil {
		headers = map[string]string{}
	}
	count := 0
	for _, v := range headers {
		if strings.TrimSpace(v) != "" {
			count++
		}
	}
	manager := cli.newAuthManager(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	session, loadErr := manager.Snapshot(ctx)
	cancel()
	authHeader := loadErr == nil

	status := map[string]any{
		"config_path":            redactUserPath(config.Path()),
		"api_headers_count":      count,
		"authorization_present":  authHeader,
		"authorization_verified": false,
		"token_expiry_known":     false,
		"browser":                cfg.Browser,
		"url_contains":           cfg.URLContains,
		"source":                 string(session.Source),
	}
	if session.Method != "" {
		status["method"] = session.Method
	}
	if session.Scope != "" {
		status["scope"] = session.Scope
	}
	if session.Email != "" {
		status["email"] = session.Email
	}
	if session.AccountID != "" {
		status["account_id"] = session.AccountID
	}
	missingOnly := errors.Is(loadErr, authn.ErrNotConfigured)
	if loadErr != nil && !missingOnly {
		status["error"] = loadErr.Error()
	}
	var tokenExpiryText string
	tokenExpiryLevel := "OK"
	if exp := session.ExpiresAt; exp > 0 {
		status["token_expiry_known"] = true
		status["token_expiry_unix"] = exp
		remaining := exp - time.Now().Unix()
		status["token_seconds_remaining"] = remaining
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

	switch mode {
	case authOutputJSON:
		return cli.renderJSON("auth status", status)
	case authOutputPlain:
		out := cli.checkedStdout()
		keys := []string{
			"config_path",
			"api_headers_count",
			"authorization_present",
			"authorization_verified",
			"token_expiry_known",
			"source",
			"browser",
			"url_contains",
		}
		for _, k := range keys {
			fmt.Fprintf(out, "%s\t%s\n", k, plainQueueField(fmt.Sprint(status[k])))
		}
		for _, key := range []string{"account_id", "email", "method", "scope", "error"} {
			if value, ok := status[key]; ok {
				fmt.Fprintf(out, "%s\t%s\n", key, plainQueueField(fmt.Sprint(value)))
			}
		}
		if exp, ok := status["token_expiry_unix"]; ok {
			fmt.Fprintf(out, "token_expiry_unix\t%v\n", exp)
		}
		if rem, ok := status["token_seconds_remaining"]; ok {
			fmt.Fprintf(out, "token_seconds_remaining\t%v\n", rem)
		}
		return cli.plainStatus("auth status", out.err)
	}

	fmt.Fprintln(cli.stdout, "auth status: WARN")
	switch {
	case authHeader:
		fmt.Fprintln(cli.stdout, "[OK] authorization: configured")
		fmt.Fprintf(cli.stdout, "[OK] credential_source: %s\n", session.Source)
		if session.Method != "" {
			fmt.Fprintf(cli.stdout, "[OK] method: %s\n", session.Method)
		}
		if session.Scope != "" {
			fmt.Fprintf(cli.stdout, "[OK] scope: %s\n", session.Scope)
		}
		if session.Email != "" {
			fmt.Fprintf(cli.stdout, "[OK] account: %s\n", session.Email)
		} else if session.AccountID != "" {
			fmt.Fprintf(cli.stdout, "[OK] account: %s\n", session.AccountID)
		}
		fmt.Fprintln(cli.stdout, "[WARN] authorization validity: not verified (run `pocketcastsctl doctor`)")
		if tokenExpiryText != "" {
			fmt.Fprintf(cli.stdout, "[%s] token_expiry: %s\n", tokenExpiryLevel, tokenExpiryText)
		} else {
			fmt.Fprintln(cli.stdout, "[WARN] token_expiry: unknown (token is not a JWT or has no exp claim)")
		}
	case missingOnly:
		fmt.Fprintln(cli.stdout, "[WARN] authorization: missing")
		fmt.Fprintln(cli.stdout, "      next: pocketcastsctl auth login")
		fmt.Fprintln(cli.stdout, "      next: pocketcastsctl auth import-browser --browser dia")
	default:
		fmt.Fprintln(cli.stdout, "[WARN] authorization: unavailable")
		fmt.Fprintf(cli.stdout, "[WARN] credential_source: %v\n", loadErr)
		fmt.Fprintln(cli.stdout, "      next:", credentialRecoveryHint(loadErr, credentialRetryHint))
	}
	fmt.Fprintf(cli.stdout, "[OK] api_headers_count: %v\n", status["api_headers_count"])
	fmt.Fprintf(cli.stdout, "[OK] browser: %v\n", status["browser"])
	fmt.Fprintf(cli.stdout, "[OK] url_contains: %v\n", status["url_contains"])
	fmt.Fprintf(cli.stdout, "[OK] config_path: %v\n", status["config_path"])
	return 0
}

func (cli invocation) runAuthVerify(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth verify", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	var outputFlags authOutputFlags
	outputFlags.register(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	mode, code := outputFlags.resolveOrReport(cli.commandHost, "auth verify")
	if code != 0 {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0, "usage: pocketcastsctl auth verify [--json|--plain]"); !ok {
		return code
	}
	cli.warnLegacyCredential(cfg)

	err := cli.appRuntime().VerifyAuth(context.Background(), cfg)

	status := map[string]any{
		"verified": false,
		"status":   "fail",
	}
	if partial, applied := errors.AsType[*authn.PartialPersistenceError](err); applied {
		status["persistence_outcome"] = partial.Outcome
	}
	switch app.KindOf(err) {
	case "":
		status["verified"] = true
		status["status"] = "ok"
	case app.KindUnauthorized:
		status["status"] = "unauthorized"
		status["error"] = strings.TrimSpace(err.Error())
	case app.KindTransient:
		status["status"] = "unverified"
		status["error"] = strings.TrimSpace(err.Error())
	default:
		if err != nil {
			status["error"] = strings.TrimSpace(err.Error())
		}
	}

	if mode == authOutputJSON || mode == authOutputPlain {
		var writeErr error
		if mode == authOutputJSON {
			writeErr = cli.printJSON(status)
		} else {
			out := cli.checkedStdout()
			fmt.Fprintf(out, "verified\t%v\n", status["verified"])
			fmt.Fprintf(out, "status\t%v\n", status["status"])
			if e, ok := status["error"]; ok {
				fmt.Fprintf(out, "error\t%s\n", plainQueueField(fmt.Sprint(e)))
			}
			if outcome, ok := status["persistence_outcome"]; ok {
				fmt.Fprintf(out, "persistence_outcome\t%s\n", outcome)
			}
			writeErr = out.err
		}
		if writeErr != nil {
			format := reportFormat(mode == authOutputJSON)
			if outcome, ok := status["persistence_outcome"]; ok {
				cli.errf("auth verify: %s, failed to write %s: %v. %s\n", outcome, format, writeErr, authOutputRecoveryHint)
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

	if err == nil {
		fmt.Fprintln(cli.stdout, "auth verify: OK")
		fmt.Fprintln(cli.stdout, "[OK] authorization: accepted by API")
		return 0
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
			return 1
		}
		fmt.Fprintln(cli.stdout, "next: pocketcastsctl auth login")
		fmt.Fprintln(cli.stdout, "next: pocketcastsctl auth import-browser --browser dia")
		return 1
	case app.KindTransient:
		fmt.Fprintln(cli.stdout, "auth verify: WARN")
		fmt.Fprintf(cli.stdout, "[WARN] authorization: unable to verify now (%v)\n", err)
		fmt.Fprintln(cli.stdout, "next:", credentialRecoveryHint(err, "retry `pocketcastsctl auth verify`"))
		return 1
	default:
		fmt.Fprintln(cli.stdout, "auth verify: FAIL")
		fmt.Fprintf(cli.stdout, "[FAIL] authorization: %v\n", err)
		fmt.Fprintln(cli.stdout, "next: pocketcastsctl auth login")
		return 1
	}
}
