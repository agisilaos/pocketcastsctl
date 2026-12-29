package main

import (
	"fmt"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runAuth(args []string, cfg config.Config) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"auth"})
	}

	switch args[0] {
	case "login":
		return cli.runAuthLogin(args[1:], cfg).exitCode
	case "import-browser":
		return cli.runAuthImportBrowser(args[1:], cfg)
	case "refresh":
		return cli.runAuthRefresh(args[1:], cfg)
	case "status":
		return cli.runAuthStatus(args[1:], cfg)
	case "verify":
		return cli.runAuthVerify(args[1:], cfg)
	case "logout":
		return cli.runAuthLogout(args[1:], cfg)
	default:
		fmt.Fprintf(cli.stderr, "unknown auth subcommand: %s\n", args[0])
		return 2
	}
}
