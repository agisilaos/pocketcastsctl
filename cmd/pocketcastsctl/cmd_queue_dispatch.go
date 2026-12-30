package main

import (
	"context"
	"strconv"
	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runQueue(args []string, cfg config.Config) int {
	if len(args) > 0 && isHelpArg(args[0]) {
		return cli.runHelp([]string{"queue"})
	}
	ctx := context.Background()
	serverModified := strconv.FormatInt(time.Now().UnixMilli(), 10)
	// Confirmation and picking must not use the write timeout.
	if len(args) > 0 && args[0] == "rm" {
		return cli.runQueueRemove(args[1:], cfg, ctx, serverModified)
	}
	ctx, cancel := cli.queueOperationContext(ctx)
	defer cancel()
	if len(args) == 0 || isQueueListingFlag(args[0]) {
		return cli.runQueueList(args, cfg, ctx, serverModified)
	}
	switch args[0] {
	case "stats", "shows":
		return cli.runQueueSummary(ctx, cfg, args[0], args[1:], serverModified)
	case "add":
		return cli.runQueueAdd(args[1:], cfg, ctx, serverModified)
	default:
		return cli.unknownSubcommand("queue", args[0])
	}
}
