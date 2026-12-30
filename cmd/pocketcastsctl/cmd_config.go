package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"pocketcastsctl/internal/config"
)

func (cli invocation) runConfig(args []string) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		return cli.runHelp([]string{"config"})
	}

	if len(args) == 2 && (args[0] == "set" || args[0] == "path") && (args[1] == "-h" || args[1] == "--help") {
		return cli.runHelp([]string{"config", args[0]})
	}

	switch args[0] {
	case "init":
		return cli.runConfigInit(args[1:])
	case "path":
		if len(args) != 1 {
			fmt.Fprintln(cli.stderr, "usage: "+usageText["config path"])
			return 2
		}
		return cli.plainStatus("config path", cli.writeLine(config.Path()))
	case "sources":
		return cli.runConfigSources(args[1:])
	case "show":
		return cli.runConfigShow(args[1:])
	case "set":
		return cli.runConfigSet(args[1:])
	default:
		return cli.unknownSubcommand("config", args[0])
	}
}

func (cli invocation) runConfigInit(args []string) int {
	fs := cli.commandFlags("config init")
	force := fs.Bool("force", false, "replace an existing config file")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	replaced, err := config.InitWithResult(*force)
	if errors.Is(err, config.ErrConfigExists) {
		cli.errln("Config already exists. Inspect it with pocketcastsctl config show --saved.")
		return 1
	}
	if err != nil {
		cli.errf("failed to write config: %s\n", displayField(err.Error()))
		return 1
	}
	action := "Created config: "
	if replaced {
		action = "Reset config to defaults: "
	}
	return cli.savedConfigStatus(fs.Name(), cli.writeLine(action+displayField(config.Path())))
}

func (cli commandHost) savedConfigStatus(name string, err error) int {
	if err != nil {
		cli.errf("%s: config saved, but writing the confirmation failed: %v. Check config show --saved before retrying.\n", name, err)
		return 1
	}
	return 0
}

func (cli commandHost) configLoadFailure(err error) int {
	cli.errf("failed to load config: %s\n", displayField(err.Error()))
	return 1
}

func (cli invocation) runConfigShow(args []string) int {
	fs := cli.commandFlags("config show")
	jsonOut := fs.Bool("json", false, "output JSON")
	reveal := fs.Bool("reveal-secrets", false, "show raw api_base_url and api_headers values")
	saved := fs.Bool("saved", false, "show persisted values without defaults or environment settings")
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}

	if *saved {
		cfg, err := config.LoadSaved()
		if err != nil {
			cli.errf("failed to load saved config: %s\n", displayField(err.Error()))
			var pathErr *os.PathError
			switch {
			case errors.Is(err, os.ErrNotExist):
				cli.errf("hint: Run `%s` to create the missing file.\n", cli.cliCommand("config init"))
			case errors.As(err, &pathErr):
				cli.errf("hint: Check `%s` and verify the path points to a readable file.\n", cli.cliCommand("config path"))
			default:
				cli.errf("hint: First back up the file. Repair the JSON or use `%s` to reset it to defaults.\n", cli.cliCommand("config init --force"))
			}
			return 1
		}
		outCfg := redactedSavedConfig(cfg, *reveal)
		if *jsonOut {
			return cli.renderJSON("config show", outCfg)
		}
		out := cli.checkedStdout()
		cli.stdout = out
		cli.printSavedConfig(outCfg)
		return cli.outputStatus(fs.Name(), out.err)
	}

	cfg, err := config.Load()
	if err != nil {
		return cli.configLoadFailure(err)
	}
	outCfg := redactedConfig(cfg, *reveal)
	if *jsonOut {
		return cli.renderJSON("config show", outCfg)
	}
	out := cli.checkedStdout()
	cli.stdout = out
	cli.printEffectiveConfig(outCfg)
	return cli.outputStatus(fs.Name(), out.err)
}

func (cli invocation) runConfigSet(args []string) int {
	if len(args) != 2 || args[0] != "browser" || strings.TrimSpace(args[1]) == "" {
		fmt.Fprintln(cli.stderr, "usage: "+usageText["config set"])
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		return cli.configLoadFailure(err)
	}
	target := cli.newBrowserTarget(args[1], "", cfg.URLContains)
	if err := target.Validate(); err != nil {
		fmt.Fprintln(cli.stderr, "config set:", err)
		fmt.Fprintln(cli.stderr, "next:", cli.cliCommand("web login --browser chromium --browser-app <name>"))
		return 2
	}
	if err := target.applicationError(); err != nil {
		target.printFailure(cli.stderr, "config set", err)
		return 1
	}
	emptyApp := ""
	if _, err := config.UpdateBrowser(config.BrowserUpdate{Browser: &target.Name, BrowserApp: &emptyApp}); err != nil {
		cli.errf("config set failed: %s\n", displayField(err.Error()))
		return 1
	}
	out := cli.checkedStdout()
	fmt.Fprintf(out, "Saved %s as the preferred Web Player browser.\n", browserLabel(target.Name))
	if !target.Dedicated {
		fmt.Fprintln(cli.stderr, "warning: Safari, Chrome, and Dia are the supported automation targets; other browsers are best effort")
	}
	if override := strings.TrimSpace(cli.getenv(config.EnvBrowser)); override != "" {
		fmt.Fprintf(cli.stderr, "This shell still uses %s (%s).\n", browserLabel(override), config.EnvBrowser)
	}
	if override := strings.TrimSpace(cli.getenv(config.EnvBrowserApp)); override != "" {
		fmt.Fprintf(cli.stderr, "warning: %s=%s overrides the saved browser application in this shell\n", config.EnvBrowserApp, displayField(override))
	}

	return cli.savedConfigStatus("config set", out.err)
}

func browserLabel(name string) string {
	switch strings.ToLower(name) {
	case "chrome", "safari", "dia", "arc", "edge", "brave", "chromium":
		return strings.ToUpper(name[:1]) + strings.ToLower(name[1:])
	}
	return displayField(name)
}

func (cli commandHost) printEffectiveConfig(cfg config.Config) {
	fmt.Fprintln(cli.stdout, "Active settings")
	cli.printSetting("Browser", browserLabel(cfg.Browser), config.EnvBrowser)
	cli.printSetting("Browser app", cfg.BrowserApp, config.EnvBrowserApp)
	cli.printSetting("Tab URL contains", cfg.URLContains, config.EnvURLContains)
	cli.printSetting("API base URL", cfg.APIBaseURL, config.EnvAPIBaseURL)
	cli.printAPIHeaders(cfg.APIHeaders)
}

func (cli commandHost) printSetting(name, value, env string) {
	if value == "" {
		value = "(empty)"
	}
	if env != "" && os.Getenv(env) != "" {
		value += " (from " + env + ")"
	}
	fmt.Fprintf(cli.stdout, "%s: %s\n", name, displayField(value))
}

func (cli commandHost) printSavedConfig(cfg config.SavedConfig) {
	fmt.Fprintln(cli.stdout, "Saved settings")
	if cfg.Browser != nil {
		cli.printSetting("Browser", browserLabel(*cfg.Browser), "")
	}
	if cfg.BrowserApp != nil {
		cli.printSetting("Browser app", *cfg.BrowserApp, "")
	}
	if cfg.URLContains != nil {
		cli.printSetting("Tab URL contains", *cfg.URLContains, "")
	}
	if cfg.APIBaseURL != nil {
		cli.printSetting("API base URL", *cfg.APIBaseURL, "")
	}
	if cfg.APIHeaders != nil {
		cli.printAPIHeaders(*cfg.APIHeaders)
	}
}

func (cli commandHost) printAPIHeaders(headers map[string]string) {
	if _, err := fmt.Fprintln(cli.stdout, "API headers:"); err != nil {
		return
	}
	if len(headers) == 0 {
		fmt.Fprintln(cli.stdout, "  (none)")
		return
	}
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, err := fmt.Fprintf(cli.stdout, "  %s: %s\n", displayField(key), displayField(headers[key])); err != nil {
			return
		}
	}
}

func redactedConfig(cfg config.Config, reveal bool) config.Config {
	out := cfg
	if reveal {
		if out.APIHeaders == nil {
			out.APIHeaders = map[string]string{}
		}
		return out
	}
	out.APIBaseURL = redactedAPIBaseURL(out.APIBaseURL)
	out.APIHeaders = redactedHeaders(out.APIHeaders)
	return out
}

func redactedSavedConfig(cfg config.SavedConfig, reveal bool) config.SavedConfig {
	if reveal {
		return cfg
	}
	if cfg.APIBaseURL != nil {
		base := redactedAPIBaseURL(*cfg.APIBaseURL)
		cfg.APIBaseURL = &base
	}
	if cfg.APIHeaders != nil {
		headers := redactedHeaders(*cfg.APIHeaders)
		cfg.APIHeaders = &headers
	}
	return cfg
}

func redactedAPIBaseURL(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.ContainsAny(raw, "?#") {
		return "[redacted]"
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil {
		return "[redacted]"
	}
	return raw
}

func redactedHeaders(headers map[string]string) map[string]string {
	redacted := make(map[string]string, len(headers))
	for key, value := range headers {
		if strings.TrimSpace(value) == "" {
			redacted[key] = ""
			continue
		}
		redacted[key] = "[redacted]"
	}
	return redacted
}
