package main

import (
	"context"

	"strconv"

	"time"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runQueue(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"queue"})
	}
	if args[0] == "api" {
		return cli.runQueueAPI(args[1:], cfg)
	}
	return cli.unknownSubcommand("queue", args[0])
}

func (cli invocation) runQueueAPI(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"queue", "api"})
	}

	// Interactive commands bound each operation separately so human input does
	// not consume the subsequent request or playback deadline.
	ctx := context.Background()
	if args[0] != "play" && args[0] != "pick" && args[0] != "rm" {
		var cancel context.CancelFunc
		ctx, cancel = cli.queueOperationContext(ctx)
		defer cancel()
	}

	serverModified := func() string { return strconv.FormatInt(time.Now().UnixMilli(), 10) }
	switch args[0] {
	case "rm":
		return cli.runQueueAPIRemove(args[1:], cfg, ctx, serverModified())
	case "stats", "shows":
		return cli.runQueueSummary(ctx, cfg, args[0], args[1:], serverModified())
	case "ls":
		return cli.runQueueAPILS(args[1:], cfg, ctx, serverModified())
	case "add":
		return cli.runQueueAPIAdd(args[1:], cfg, ctx, serverModified())
	case "play":
		return cli.runQueueAPIPlay(args[1:], cfg, ctx)
	case "pick":
		return cli.runQueueAPIPick(args[1:], cfg, ctx)
	default:
		return cli.unknownSubcommand("queue api", args[0])
	}
}
