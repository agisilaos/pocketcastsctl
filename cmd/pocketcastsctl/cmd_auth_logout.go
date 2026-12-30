package main

import (
	"context"
	"fmt"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

type logoutReport struct {
	Command string `json:"command"`
	Status  string `json:"status"`
	Warning string `json:"warning,omitempty"`
}

func (cli invocation) runAuthLogout(args []string, cfg config.Config) int {
	fs := cli.commandFlags("auth logout")
	mode, ok, code := cli.parseAuthFlags(fs, args)
	if !ok {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := authn.Logout(ctx, cfg, cli.credentialStoreFactory()); err != nil {
		return cli.renderAuthCommandError("auth logout", "auth.logout.failed", err, mode, 1)
	}
	warning := ""
	if environmentTokenActive() {
		warning = config.EnvAccessToken + " still overrides saved sessions; unset it to finish logging out"
	}
	var writeErr error
	switch mode {
	case authOutputJSON:
		result := logoutReport{Command: "auth logout", Status: "ok", Warning: warning}
		writeErr = cli.printJSON(result)
	case authOutputPlain:
		out := cli.checkedStdout()
		fmt.Fprintln(out, "status\tok")
		fmt.Fprintln(out, "command\tauth logout")
		if warning != "" {
			fmt.Fprintf(out, "warning\t%s\n", warning)
		}
		writeErr = out.err
	default:
		out := cli.checkedStdout()
		if warning != "" {
			fmt.Fprintln(out, "CLI still uses POCKETCASTS_ACCESS_TOKEN.\nNo saved CLI session remains.\nTo sign out in this shell, run unset POCKETCASTS_ACCESS_TOKEN")
		} else {
			fmt.Fprintln(out, "Signed out of the CLI.\nWeb Player sign-in is unchanged.")
		}
		writeErr = out.err
	}
	code = cli.authSuccessStatus("auth logout", mode, writeErr)
	if code != 0 && warning != "" {
		cli.errln("warning:", warning)
	}
	return code
}
