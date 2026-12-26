package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var (
	ErrConfigExists        = errors.New("config file already exists")
	ErrAPIBaseURLOverride  = errors.New("saved API sessions cannot be changed while the API base URL is overridden")
	ErrUnknownAuthFields   = errors.New("config contains unsupported auth fields")
	ErrDurabilityUncertain = errors.New("config was replaced but directory synchronization failed")
)

// SavedConfig is the known, persisted portion of a config document. Pointer
// fields distinguish an absent saved value from an explicitly saved zero value.
// Unknown document fields remain private and are not exposed by LoadSaved.
type SavedConfig struct {
	Browser     *string            `json:"browser,omitempty"`
	BrowserApp  *string            `json:"browser_app,omitempty"`
	URLContains *string            `json:"url_contains,omitempty"`
	APIBaseURL  *string            `json:"api_base_url,omitempty"`
	APIHeaders  *map[string]string `json:"api_headers,omitempty"`
	Auth        *AuthConfig        `json:"auth,omitempty"`
}

// BrowserUpdate describes the persisted browser fields a command explicitly
// chose to change. Nil fields are left untouched.
type BrowserUpdate struct {
	Browser    *string
	BrowserApp *string
}

type document map[string]json.RawMessage

// Each write owns its publication operations. Rename publishes the file,
// and a subsequent directory sync confirms durability.
type documentWriter struct {
	rename  func(oldPath, newPath string) error
	syncDir func(path string) error
}

func filesystemWriter() documentWriter {
	return documentWriter{rename: os.Rename, syncDir: syncDirectory}
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func LoadSaved() (SavedConfig, error) {
	path := Path()
	doc, exists, err := readDocument(path)
	if err != nil {
		return SavedConfig{}, err
	}
	if !exists {
		return SavedConfig{}, fmt.Errorf("read %s: %w", path, os.ErrNotExist)
	}

	var saved SavedConfig
	if err := decodeKnown(doc, &saved); err != nil {
		return SavedConfig{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return saved, nil
}

// Init writes the canonical default document. Existing files are preserved
// unless force is true.
func Init(force bool) error {
	return filesystemWriter().initialize(force)
}

func (w documentWriter) initialize(force bool) error {
	_, err := w.standalone(func(locked *lockedWriter) (Config, Publication, error) {
		return locked.initialize(force)
	})
	return err
}

func (w *lockedWriter) initialize(force bool) (Config, Publication, error) {
	if w.writer == nil {
		return Config{}, NotPublished, errors.New("config write outside session lock")
	}
	if !force {
		if _, err := os.Stat(w.path); err == nil {
			return Config{}, NotPublished, fmt.Errorf("%w: %s", ErrConfigExists, w.path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return Config{}, NotPublished, err
		}
	}
	doc, err := defaultDocument()
	if err != nil {
		return Config{}, NotPublished, err
	}
	state, err := w.writeDocument(doc)
	return Config{}, state, err
}

// UpdateBrowser persists only the explicitly selected browser fields.
func UpdateBrowser(update BrowserUpdate) (Config, error) {
	return filesystemWriter().updateBrowser(update)
}

func (w documentWriter) updateBrowser(update BrowserUpdate) (Config, error) {
	return w.standalone(func(locked *lockedWriter) (Config, Publication, error) {
		return locked.updateBrowser(update)
	})
}

func (w *lockedWriter) updateBrowser(update BrowserUpdate) (Config, Publication, error) {
	return w.updateDocument(func(doc document) error {
		if update.Browser != nil {
			if err := setDocumentValue(doc, "browser", *update.Browser); err != nil {
				return err
			}
		}
		if update.BrowserApp != nil {
			if err := setDocumentValue(doc, "browser_app", *update.BrowserApp); err != nil {
				return err
			}
		}
		return nil
	})
}

// ValidateAuthUpdate fails before issuer-bound network or Keychain work when
// the saved document cannot safely accept auth metadata from apiBaseURL.
func ValidateAuthUpdate(apiBaseURL string) error {
	doc, err := readDocumentForUpdate(Path())
	if err != nil {
		return err
	}
	return validateAuthUpdate(doc, apiBaseURL)
}

// UpdateAuth replaces known auth metadata and removes a legacy plaintext
// Authorization header without changing unrelated persisted settings.
func UpdateAuth(apiBaseURL string, auth AuthConfig) (Config, error) {
	return filesystemWriter().updateAuth(apiBaseURL, auth)
}

func (w documentWriter) updateAuth(apiBaseURL string, auth AuthConfig) (Config, error) {
	return w.standalone(func(locked *lockedWriter) (Config, Publication, error) {
		return locked.UpdateAuth(apiBaseURL, auth)
	})
}

func (w *lockedWriter) UpdateAuth(apiBaseURL string, auth AuthConfig) (Config, Publication, error) {
	return w.updateDocument(func(doc document) error {
		if err := validateAuthUpdate(doc, apiBaseURL); err != nil {
			return err
		}
		deleteDocumentField(doc, "auth")
		if err := setDocumentValue(doc, "auth", auth); err != nil {
			return err
		}
		return removeAuthorizationHeader(doc)
	})
}

// ClearAuth removes the complete auth object and any legacy plaintext
// Authorization header. Explicit logout is allowed to discard unknown auth
// fields so older binaries cannot leave a newer saved session active.
func ClearAuth() (Config, error) {
	return filesystemWriter().standalone((*lockedWriter).ClearAuth)
}

func (w *lockedWriter) ClearAuth() (Config, Publication, error) {
	return w.updateDocument(func(doc document) error {
		deleteDocumentField(doc, "auth")
		return removeAuthorizationHeader(doc)
	})
}

func deleteDocumentField(doc document, name string) {
	for key := range doc {
		if strings.EqualFold(key, name) {
			delete(doc, key)
		}
	}
}

func decodeKnown(doc document, target any) error {
	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

func readDocument(path string) (document, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var doc document
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}
	if doc == nil {
		return nil, false, fmt.Errorf("parse %s: top-level config must be an object", path)
	}
	return doc, true, nil
}

func readDocumentForUpdate(path string) (document, error) {
	doc, exists, err := readDocument(path)
	if err != nil {
		return nil, err
	}
	if exists {
		if _, err := resolve(doc, false); err != nil {
			return nil, err
		}
		return doc, nil
	}
	return defaultDocument()
}

func (w *lockedWriter) updateDocument(change func(document) error) (Config, Publication, error) {
	if w.writer == nil {
		return Config{}, NotPublished, errors.New("config write outside session lock")
	}
	doc, err := readDocumentForUpdate(w.path)
	if err != nil {
		return Config{}, NotPublished, err
	}
	if err := change(doc); err != nil {
		return Config{}, NotPublished, err
	}
	// Resolve this update before rename. A later read could observe a different
	// document or fail and make a published session look safe to roll back.
	updated, err := resolve(doc, true)
	if err != nil {
		return Config{}, NotPublished, err
	}
	state, err := w.writeDocument(doc)
	if state == NotPublished {
		return Config{}, NotPublished, err
	}
	return updated, state, err
}

func defaultDocument() (document, error) {
	b, err := json.Marshal(Default())
	if err != nil {
		return nil, err
	}
	var doc document
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func setDocumentValue(doc document, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	doc[key] = b
	return nil
}

func validateAuthUpdate(doc document, apiBaseURL string) error {
	saved, err := resolve(doc, false)
	if err != nil {
		return err
	}
	if NormalizeAPIBaseURL(saved.APIBaseURL) != NormalizeAPIBaseURL(apiBaseURL) {
		return fmt.Errorf("%w: effective %q, saved %q", ErrAPIBaseURLOverride, apiBaseURL, saved.APIBaseURL)
	}
	unknown, err := unknownAuthFields(doc)
	if err != nil {
		return err
	}
	if len(unknown) != 0 {
		return fmt.Errorf("%w: %s", ErrUnknownAuthFields, strings.Join(unknown, ", "))
	}
	return nil
}

func unknownAuthFields(doc document) ([]string, error) {
	known := map[string]bool{
		"session_key": true,
		"account_id":  true,
		"email":       true,
		"method":      true,
		"scope":       true,
		"expires_at":  true,
	}
	var unknown []string
	for name, raw := range doc {
		if !strings.EqualFold(name, "auth") {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("parse %s auth: %w", Path(), err)
		}
		for key := range fields {
			if !known[strings.ToLower(key)] {
				unknown = append(unknown, key)
			}
		}
	}
	sort.Strings(unknown)
	return unknown, nil
}

func removeAuthorizationHeader(doc document) error {
	for name, raw := range doc {
		if !strings.EqualFold(name, "api_headers") || string(raw) == "null" {
			continue
		}
		var headers map[string]string
		if err := json.Unmarshal(raw, &headers); err != nil {
			return fmt.Errorf("parse %s api_headers: %w", Path(), err)
		}
		for key := range headers {
			if strings.EqualFold(strings.TrimSpace(key), "Authorization") {
				delete(headers, key)
			}
		}
		if err := setDocumentValue(doc, name, headers); err != nil {
			return err
		}
	}
	return nil
}

func (w *lockedWriter) writeDocument(doc document) (Publication, error) {
	p := w.path
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return NotPublished, err
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return NotPublished, err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return NotPublished, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return NotPublished, err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return NotPublished, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return NotPublished, err
	}
	if err := tmp.Close(); err != nil {
		return NotPublished, err
	}
	if err := w.writer.rename(tmpPath, p); err != nil {
		return NotPublished, err
	}
	if err := w.writer.syncDir(dir); err != nil {
		return PublishedUnconfirmed, fmt.Errorf("%w: %v", ErrDurabilityUncertain, err)
	}
	return PublishedDurable, nil
}
