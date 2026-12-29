package har

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const redactionMarker = "<redacted>"

func RedactFile(inPath, outPath string) error {
	b, err := os.ReadFile(inPath)
	if err != nil {
		return err
	}

	// Validate the same fields as summarize and graphql before redacting.
	// Keep the full document for metadata outside File, such as timings.
	if _, err := parseFile(b); err != nil {
		return err
	}
	var root any
	// parseFile already rejected trailing data. Keep sizes and fractional
	// timings in their original representation instead of rounding to float64.
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return fmt.Errorf("parse HAR: %w", err)
	}

	if err := redactMetadata(root); err != nil {
		return fmt.Errorf("redact HAR: %w", err)
	}
	if err := redactHAR(root); err != nil {
		return fmt.Errorf("redact HAR: %w", err)
	}

	return writeRedactedFile(outPath, root)
}

// Free-form comments can appear at any depth. Filenames, server addresses
// and cache validators can also identify an upload, host or resource.
func redactMetadata(v any) error {
	switch value := v.(type) {
	case map[string]any:
		for key, child := range value {
			if strings.HasPrefix(key, "_") {
				delete(value, key)
				continue
			}
			sensitive := false
			for _, name := range [...]string{"comment", "fileName", "serverIPAddress", "eTag"} {
				if key == name {
					sensitive = true
					break
				}
				if err := rejectCaseAlias(key, name); err != nil {
					return err
				}
			}
			if sensitive {
				value[key] = redactionMarker
				continue
			}
			if err := redactMetadata(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range value {
			if err := redactMetadata(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeRedactedFile(path string, root any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".pocketcastsctl-har-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(root); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func rejectCaseAlias(actual, canonical string) error {
	if actual != canonical && strings.EqualFold(actual, canonical) {
		return fmt.Errorf("%s has noncanonical casing", canonical)
	}
	return nil
}

// encoding/json accepts case aliases when reading structs, but map lookups
// below are exact. Reject aliases even when the canonical key is also present.
func rejectCaseAliases(m map[string]any, keys ...string) error {
	for actual := range m {
		for _, key := range keys {
			if err := rejectCaseAlias(actual, key); err != nil {
				return err
			}
		}
	}
	return nil
}

func redactHAR(root any) error {
	m, ok := root.(map[string]any)
	if !ok {
		return fmt.Errorf("root is %T, want object", root)
	}
	if err := rejectCaseAliases(m, "log"); err != nil {
		return err
	}
	log, ok := m["log"].(map[string]any)
	if !ok {
		return fmt.Errorf("log is %T, want object", m["log"])
	}
	if err := rejectCaseAliases(log, "entries"); err != nil {
		return fmt.Errorf("log.%w", err)
	}
	entries, ok := log["entries"].([]any)
	if !ok {
		return fmt.Errorf("log.entries is %T, want array", log["entries"])
	}

	// Page titles can contain a full URL or arbitrary private text. Keep page
	// IDs and timings so entries still point to the original page.
	if err := redactArrayField(log, "pages", "title"); err != nil {
		return fmt.Errorf("log.%w", err)
	}

	for i, entry := range entries {
		em, ok := entry.(map[string]any)
		if !ok {
			return fmt.Errorf("log.entries[%d] is %T, want object", i, entry)
		}
		if err := rejectCaseAliases(em, "request", "response"); err != nil {
			return fmt.Errorf("log.entries[%d].%w", i, err)
		}
		request, ok := em["request"].(map[string]any)
		if !ok {
			return fmt.Errorf("log.entries[%d].request is %T, want object", i, em["request"])
		}
		if value, present := request["method"]; present && value == nil {
			return fmt.Errorf("log.entries[%d].request.method cannot be null", i)
		}
		if err := redactRequest(request); err != nil {
			return fmt.Errorf("log.entries[%d].request: %w", i, err)
		}
		response, ok := em["response"].(map[string]any)
		if !ok {
			return fmt.Errorf("log.entries[%d].response is %T, want object", i, em["response"])
		}
		if value, present := response["status"]; present && value == nil {
			return fmt.Errorf("log.entries[%d].response.status cannot be null", i)
		}
		if err := redactResponse(response); err != nil {
			return fmt.Errorf("log.entries[%d].response: %w", i, err)
		}
	}
	return nil
}

func redactRequest(request map[string]any) error {
	// HARs duplicate sensitive values across raw URLs, structured fields, and
	// bodies. Redact every value at those boundaries instead of classifying
	// token names, which is easy to bypass with aliases such as refresh_token.
	if err := redactURLField(request, "url"); err != nil {
		return err
	}
	for _, key := range []string{"headers", "cookies", "queryString"} {
		if err := redactArrayField(request, key, "value"); err != nil {
			return err
		}
	}

	if err := rejectCaseAliases(request, "postData"); err != nil {
		return err
	}
	postDataValue, exists := request["postData"]
	if !exists || postDataValue == nil {
		return nil
	}
	postData, ok := postDataValue.(map[string]any)
	if !ok {
		return fmt.Errorf("postData is %T, want object", postDataValue)
	}
	if err := redactValue(postData, "text"); err != nil {
		return fmt.Errorf("postData.%w", err)
	}
	return redactArrayField(postData, "params", "value")
}

func redactResponse(response map[string]any) error {
	if err := redactURLField(response, "redirectURL"); err != nil {
		return err
	}
	for _, key := range []string{"headers", "cookies"} {
		if err := redactArrayField(response, key, "value"); err != nil {
			return err
		}
	}
	if err := rejectCaseAliases(response, "content"); err != nil {
		return err
	}
	contentValue, exists := response["content"]
	if !exists || contentValue == nil {
		return nil
	}
	content, ok := contentValue.(map[string]any)
	if !ok {
		return fmt.Errorf("content is %T, want object", contentValue)
	}
	if err := redactValue(content, "text"); err != nil {
		return fmt.Errorf("content.%w", err)
	}
	return nil
}

func redactURLField(m map[string]any, key string) error {
	if err := rejectCaseAliases(m, key); err != nil {
		return err
	}
	value, exists := m[key]
	if !exists || value == nil {
		return nil
	}
	raw, ok := value.(string)
	if !ok {
		return fmt.Errorf("%s is %T, want string", key, value)
	}
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" {
		m[key] = redactionMarker
		return nil
	}
	// Parameter names remain available in queryString; the raw URL only needs
	// the origin and path for safe endpoint diagnostics.
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	m[key] = u.String()
	return nil
}

func redactArrayField(m map[string]any, key, field string) error {
	if err := rejectCaseAliases(m, key); err != nil {
		return err
	}
	value, exists := m[key]
	if !exists || value == nil {
		return nil
	}
	values, ok := value.([]any)
	if !ok {
		return fmt.Errorf("%s is %T, want array", key, value)
	}
	for i, item := range values {
		entry, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("%s[%d] is %T, want object", key, i, item)
		}
		if err := redactValue(entry, field); err != nil {
			return fmt.Errorf("%s[%d].%w", key, i, err)
		}
	}
	return nil
}

func redactValue(m map[string]any, field string) error {
	if err := rejectCaseAliases(m, field); err != nil {
		return err
	}
	if _, ok := m[field]; ok {
		m[field] = redactionMarker
	}
	return nil
}
