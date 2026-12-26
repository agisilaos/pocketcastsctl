package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthLogout(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth logout", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	var outputFlags authOutputFlags
	outputFlags.register(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	mode, code := outputFlags.resolveOrReport(cli.commandHost, "auth logout")
	if code != 0 {
		return code
	}
	if fs.NArg() != 0 {
		return cli.renderAuthCommandError("auth logout", "auth.usage", errors.New("usage: pocketcastsctl auth logout [--json|--plain]"), mode, 2)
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
	switch mode {
	case authOutputJSON:
		result := map[string]any{"status": "ok", "command": "auth logout"}
		if warning != "" {
			result["warning"] = warning
		}
		code := cli.renderAuthSuccessJSON("auth logout", result)
		if code != 0 && warning != "" {
			cli.errln("warning:", warning)
		}
		return code
	case authOutputPlain:
		fmt.Fprintln(cli.stdout, "status\tok")
		fmt.Fprintln(cli.stdout, "command\tauth logout")
		if warning != "" {
			fmt.Fprintf(cli.stdout, "warning\t%s\n", warning)
		}
		return 0
	default:
		fmt.Fprintln(cli.stdout, "auth logout: OK")
		if warning != "" {
			fmt.Fprintln(cli.stdout, "warning:", warning)
		}
		return 0
	}
}
