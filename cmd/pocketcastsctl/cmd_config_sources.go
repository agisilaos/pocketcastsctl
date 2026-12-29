package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

type sourceRow struct {
	Setting     string `json:"setting"`
	Source      string `json:"source"`
	Saved       string `json:"saved"`
	Environment string `json:"environment"`
	Description string `json:"description"`
}

var sourceSettings = []string{"profile", "browser", "browser_app", "url_contains", "api_base_url", "api_headers", "auth", "credential", "queue_cache"}

func stringSource(name, env string, saved *string, description string) sourceRow {
	row := sourceRow{name, "default", "absent", env, description}
	if saved != nil {
		row.Saved = "empty"
		if *saved != "" {
			row.Source, row.Saved = "saved", "set"
		}
	}
	if os.Getenv(env) != "" {
		row.Source = "environment"
	}
	return row
}

// Only fixed labels leave this function, even when a profile contains private URLs.
func configSources(saved config.SavedConfig, exists bool) []sourceRow {
	profile := stringSource("profile", config.EnvConfigPath, nil, "Location of the configuration file.")
	if exists {
		profile.Saved = "present"
	}
	headers := sourceRow{"api_headers", "default", "absent", "", "Additional API request headers."}
	auth := sourceRow{"auth", "default", "absent", "", "Saved session metadata."}
	var cfg config.Config
	if saved.APIHeaders != nil {
		cfg.APIHeaders = *saved.APIHeaders
		headers.Source, headers.Saved = "saved", "set"
		if len(cfg.APIHeaders) == 0 {
			headers.Saved = "empty"
		}
	}
	if saved.Auth != nil {
		cfg.Auth = *saved.Auth
		auth.Source, auth.Saved = "saved", "set"
		if cfg.Auth == (config.AuthConfig{}) {
			auth.Saved = "empty"
		}
	}
	credential := sourceRow{"credential", string(authutil.ConfiguredSource(cfg)), "n/a", config.EnvAccessToken, "Selected API credential source. Availability is unchecked."}
	cache := sourceRow{"queue_cache", "default", "n/a", upnextcache.EnvUpNextCache, "Queue display cache preference. Only 1 opts in."}
	if upnextcache.DisplayOptIn() {
		cache.Source = "environment"
	}
	return []sourceRow{
		profile,
		stringSource("browser", config.EnvBrowser, saved.Browser, "Preferred Web Player browser."),
		stringSource("browser_app", config.EnvBrowserApp, saved.BrowserApp, "Application name for browser automation."),
		stringSource("url_contains", config.EnvURLContains, saved.URLContains, "Text used to find the player tab."),
		stringSource("api_base_url", config.EnvAPIBaseURL, saved.APIBaseURL, "Base URL for API requests."),
		headers, auth, credential, cache,
	}
}

func (cli invocation) runConfigSources(args []string) int {
	fs := cli.commandFlags("config sources")
	jsonOut := fs.Bool("json", false, "write an array of setting sources")
	plain := fs.Bool("plain", false, "write tab-separated sources")
	overrides := fs.Bool("overrides", false, "only show settings selected by the environment")
	var setting string
	fs.Func("setting", "limit output to one setting", func(name string) error {
		if !slices.Contains(sourceSettings, name) {
			return fmt.Errorf("choose from %s", strings.Join(sourceSettings, ", "))
		}
		setting = name
		return nil
	})
	table := registerTable(fs)
	if ok, code := cli.parseFlagsOrExit(fs, args); !ok {
		return code
	}
	if ok, code := cli.requireExactPositionalArgsOrExit(fs, 0); !ok {
		return code
	}
	if *jsonOut && *plain {
		cli.errf("%s: choose either --json or --plain\n", fs.Name())
		return 2
	}
	if err := table.selectRows(plain, *jsonOut); err != nil {
		cli.errf("%s: %v\n", fs.Name(), err)
		return 2
	}
	saved, err := config.LoadSaved()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		cli.errf("%s: cannot read or parse configuration. Check config path and the saved file.\n", fs.Name())
		return 1
	}
	rows := slices.DeleteFunc(configSources(saved, err == nil), func(r sourceRow) bool {
		return (setting != "" && setting != r.Setting) || (*overrides && r.Source != "environment")
	})
	if *jsonOut {
		return cli.renderJSON(fs.Name(), rows)
	}
	out := cli.checkedStdout()
	if *plain {
		if err := table.writeHeader(out); err != nil {
			return cli.tableStatus(table, err)
		}
		for _, r := range rows {
			if err := table.writeRow(out, r.Setting, r.Source, r.Saved, r.Environment, r.Description); err != nil {
				return cli.tableStatus(table, err)
			}
		}
		return cli.tableStatus(table, out.err)
	}
	if len(rows) == 0 {
		fmt.Fprintln(out, "No matching environment overrides.")
	}
	for _, r := range rows {
		fmt.Fprintf(out, "%-14s %-14s saved=%-8s %s\n", r.Setting, r.Source, r.Saved, r.Environment)
		fmt.Fprintf(out, "  %s\n", r.Description)
	}
	return cli.outputStatus(fs.Name(), out.err)
}
