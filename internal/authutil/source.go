package authutil

import (
	"os"
	"strings"

	"pocketcastsctl/internal/config"
)

type Source string

const (
	SourceNone        Source = "none"
	SourceEnvironment Source = "environment"
	SourceKeychain    Source = "keychain"
	SourceLegacy      Source = "legacy_config"
	SourceConflict    Source = "conflicting_legacy_headers"
)

// ConflictingAuthorizationError deliberately omits the header values.
type ConflictingAuthorizationError struct{}

func (*ConflictingAuthorizationError) Error() string {
	return "conflicting Authorization values in api_headers. Keep only one credential or remove the legacy headers"
}

// ConfiguredSource reports the selected source without reading Keychain.
// A saved session may still be unavailable when the manager resolves it.
func ConfiguredSource(cfg config.Config) Source {
	source, _ := ConfiguredCredential(cfg)
	return source
}

// ConfiguredCredential selects one source and returns its token only when
// already present in the environment or legacy config. A saved session key
// always wins over a legacy token, even if a later Keychain read fails.
func ConfiguredCredential(cfg config.Config) (Source, string) {
	if token := NormalizeToken(os.Getenv(config.EnvAccessToken)); token != "" {
		return SourceEnvironment, token
	}
	if strings.TrimSpace(cfg.Auth.SessionKey) != "" {
		return SourceKeychain, ""
	}
	return legacyCredential(cfg.APIHeaders)
}

// SameLegacyCredential compares the selected credentials in two saved header sets
// without letting an environment override mask a change on disk.
func SameLegacyCredential(a, b map[string]string) bool {
	sourceA, tokenA := legacyCredential(a)
	sourceB, tokenB := legacyCredential(b)
	return sourceA == sourceB && tokenA == tokenB
}

// Header names are case-insensitive, but a config can contain distinct JSON
// keys for the same header. Map iteration must never choose the active account.
func legacyCredential(headers map[string]string) (Source, string) {
	var token string
	for name, value := range headers {
		if !strings.EqualFold(strings.TrimSpace(name), "Authorization") {
			continue
		}
		candidate := NormalizeToken(value)
		if candidate == "" {
			continue
		}
		if token != "" && candidate != token {
			return SourceConflict, ""
		}
		token = candidate
	}
	if token == "" {
		return SourceNone, ""
	}
	return SourceLegacy, token
}
