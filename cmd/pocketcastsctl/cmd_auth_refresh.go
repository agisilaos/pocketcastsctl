package main

import (
	"context"
	"errors"
	"flag"
	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthRefresh(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth refresh", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	var outputFlags authOutputFlags
	outputFlags.register(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	mode, code := outputFlags.resolveOrReport(cli.commandHost, "auth refresh")
	if code != 0 {
		return code
	}
	if fs.NArg() != 0 {
		return cli.renderAuthCommandError("auth refresh", "auth.usage", errors.New("usage: pocketcastsctl auth refresh [--json|--plain]"), mode, 2)
	}

	manager := cli.newAuthManager(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := manager.ForceRefresh(ctx); err != nil {
		return cli.renderAuthCommandError("auth refresh", "auth.refresh.failed", err, mode, 1)
	}
	session, err := manager.Snapshot(ctx)
	if err != nil {
		return cli.renderAuthCommandError("auth refresh", "auth.status.failed", err, mode, 1)
	}
	return cli.renderAuthSuccess("auth refresh", session.SessionMetadata, "", "", mode)
}
