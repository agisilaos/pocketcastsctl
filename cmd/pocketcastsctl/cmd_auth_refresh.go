package main

import (
	"context"
	"flag"
	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthRefresh(args []string, cfg config.Config) int {
	fs := flag.NewFlagSet("auth refresh", flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	mode, ok, code := cli.parseAuthFlags(fs, args)
	if !ok {
		return code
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
