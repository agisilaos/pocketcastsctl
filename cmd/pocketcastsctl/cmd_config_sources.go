package main

import (
	"errors"
	"fmt"
	"os"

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
	saved, err := config.LoadSourceInputs()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		cli.errf("%s: cannot read or parse configuration. Check config path and the saved file.\n", fs.Name())
		return 1
	}
	rows := configSources(saved, err == nil)
	if *jsonOut {
		return cli.renderJSON(fs.Name(), rows)
	}
	out := cli.checkedStdout()
	for _, r := range rows {
		if *plain {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", r.Setting, r.Source, r.Saved, r.Environment)
			continue
		}
		fmt.Fprintf(out, "%-14s %-14s saved=%-8s %s\n", r.Setting, r.Source, r.Saved, r.Environment)
		fmt.Fprintf(out, "  %s\n", r.Description)
	}
	return cli.outputStatus(fs.Name(), out.err)
}
