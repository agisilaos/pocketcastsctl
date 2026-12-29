package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvConfigPath  = "POCKETCASTS_CONFIG"
	EnvBrowser     = "POCKETCASTS_BROWSER"
	EnvBrowserApp  = "POCKETCASTS_BROWSER_APP"
	EnvURLContains = "POCKETCASTS_URL_CONTAINS"
	EnvAPIBaseURL  = "POCKETCASTS_API_BASE_URL"
	EnvAccessToken = "POCKETCASTS_ACCESS_TOKEN"
)

// AuthConfig contains non-secret metadata for the saved API session. Token
// material is stored in the operating system credential store under SessionKey.
type AuthConfig struct {
	SessionKey string `json:"session_key,omitempty"`
	AccountID  string `json:"account_id,omitempty"`
	Email      string `json:"email,omitempty"`
	Method     string `json:"method,omitempty"`
	Scope      string `json:"scope,omitempty"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
}

// Config is the effective runtime configuration after defaults and environment
// settings have been applied. Callers must never serialize it as persisted state.
type Config struct {
	Browser     string            `json:"browser"`
	BrowserApp  string            `json:"browser_app"`
	URLContains string            `json:"url_contains"`
	APIBaseURL  string            `json:"api_base_url"`
	APIHeaders  map[string]string `json:"api_headers"`
	Auth        AuthConfig        `json:"auth,omitempty"`
}

func Default() Config {
	return Config{
		Browser:     "chrome",
		BrowserApp:  "",
		URLContains: "pocketcasts.com",
		APIBaseURL:  "https://api.pocketcasts.com",
		APIHeaders:  map[string]string{},
	}
}

func Path() string {
	if p := os.Getenv(EnvConfigPath); p != "" {
		return p
	}
	return profilePath(defaultPath())
}

func profilePath(path string) string {
	if path != "" {
		return path
	}
	return "pocketcastsctl-config.json"
}

func defaultPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "pocketcastsctl", "config.json")
}

// StatePath keeps the original playback record for the default profile.
// A custom profile can live in a shared directory or itself be named
// state.json. Scope both the record and its lock to the profile filename.
func StatePath() string {
	def := defaultPath()
	profile := os.Getenv(EnvConfigPath)
	if profile == "" {
		profile = profilePath(def)
	}
	if profile == def && def != "" {
		return filepath.Join(filepath.Dir(def), "state.json")
	}
	dir, name := filepath.Split(profile)
	if dir == "" {
		dir = "." + string(os.PathSeparator)
	}
	if def != "" && matchesProfileName(dir, name, filepath.Base(def)) {
		// Before first use, the directory may not exist yet. Never collapse
		// ".." here because a preceding symlink can change its meaning.
		if path, err := filepath.Abs(dir); err == nil && path == filepath.Dir(def) &&
			!strings.Contains(filepath.ToSlash("/"+dir), "/../") {
			return filepath.Join(path, "state.json")
		}
		parent, err := os.Stat(dir)
		standard, defErr := os.Stat(filepath.Dir(def))
		if err == nil && defErr == nil && os.SameFile(parent, standard) {
			return filepath.Join(filepath.Dir(def), "state.json")
		}
	}
	// Let the volume compare filenames, including case and Unicode aliases.
	// A separate component leaves room for the lock even at NAME_MAX.
	if name == ".." {
		name = "." // Invalid profile paths must stay inside the state directory.
	}
	return dir + filepath.Join(".pocketcastsctl-state", name, "state.json")
}

func Load() (Config, error) {
	return load(Path())
}

func load(path string) (Config, error) {
	doc, exists, err := readDocument(path)
	if err != nil {
		return Config{}, err
	}
	if !exists {
		cfg := Default()
		applyEnvironment(&cfg)
		return cfg, nil
	}
	return resolve(path, doc, true)
}

// RequestBaseURL defaults only an omitted base. Clients must reject a
// nonempty override that trims to empty before sending credentials.
func RequestBaseURL(value string) string {
	if value == "" {
		return Default().APIBaseURL
	}
	return strings.TrimRight(strings.TrimSpace(value), "/")
}

// NormalizeAPIBaseURL is the canonical issuer identity used by config guards
// and credential-store keys.
func NormalizeAPIBaseURL(value string) string {
	value = strings.TrimRight(strings.TrimSpace(value), "/")
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)
	return parsed.String()
}

func applyEnvironment(cfg *Config) {
	if v := os.Getenv(EnvBrowser); v != "" {
		cfg.Browser = v
	}
	if v := os.Getenv(EnvBrowserApp); v != "" {
		cfg.BrowserApp = v
	}
	if v := os.Getenv(EnvURLContains); v != "" {
		cfg.URLContains = v
	}
	if v := os.Getenv(EnvAPIBaseURL); v != "" {
		cfg.APIBaseURL = v
	}
}

func resolve(path string, doc document, environment bool) (Config, error) {
	var cfg Config
	if err := decodeKnown(doc, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	defaults := Default()
	if cfg.Browser == "" {
		cfg.Browser = defaults.Browser
	}
	if cfg.BrowserApp == "" {
		cfg.BrowserApp = defaults.BrowserApp
	}
	if cfg.URLContains == "" {
		cfg.URLContains = defaults.URLContains
	}
	if cfg.APIBaseURL == "" {
		cfg.APIBaseURL = defaults.APIBaseURL
	}
	if cfg.APIHeaders == nil {
		cfg.APIHeaders = defaults.APIHeaders
	}
	if environment {
		applyEnvironment(&cfg)
	}
	return cfg, nil
}
