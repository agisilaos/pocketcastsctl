package main

import (
	"context"
	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuthRefresh(args []string, cfg config.Config) int {
	fs := cli.commandFlags("auth refresh")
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
