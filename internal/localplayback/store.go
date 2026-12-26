package localplayback

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const stateSchemaVersion = 1

// Older binaries must refuse a native stream rather than treating an
// unfamiliar player as a corrupt record and abandoning a running process.
const streamStateVersion = 2

type stateRecord struct {
	Version     int             `json:"version"`
	Process     processIdentity `json:"process"`
	Player      string          `json:"player"`
	EpisodeUUID string          `json:"episode_uuid,omitempty"`
	Title       string          `json:"title,omitempty"`
	LaunchedAt  time.Time       `json:"launched_at"`
	CacheFile   string          `json:"cache_file,omitempty"`
}

func (record stateRecord) valid() bool {
	if !record.Process.valid() || record.LaunchedAt.IsZero() {
		return false
	}
	if record.Version == streamStateVersion {
		return record.Player == "audioqueue" && record.CacheFile == ""
	}
	return record.Version == stateSchemaVersion && (record.Player == "mpv" || record.Player == "afplay")
}

type loadKind uint8

const (
	loadMissing loadKind = iota
	loadCurrent
	loadLegacy
	loadMalformed
)

type loadResult struct {
	kind   loadKind
	record stateRecord
}

type stateStore interface {
	Load() (loadResult, error)
	Save(stateRecord) error
	Clear() error
}

type fileStateStore struct {
	path       string
	renameFile func(string, string) error
}

// encoding/json merges repeated objects and accepts case aliases. Never
// assemble a signal target or cleanup authorization from duplicate fields.
type stateField[T any] struct {
	value T
	seen  bool
}

func (f *stateField[T]) UnmarshalJSON(data []byte) error {
	if f.seen {
		return errors.New("duplicate playback state field")
	}
	f.seen = true
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&f.value)
}

type savedIdentity struct {
	PID   stateField[int]   `json:"pid"`
	Birth stateField[int64] `json:"birth_unix_micros"`
}

func (store fileStateStore) Load() (loadResult, error) {
	data, err := os.ReadFile(store.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return loadResult{kind: loadMissing}, nil
		}
		return loadResult{}, err
	}

	// The common case needs only one strict decode. If that fails, read
	// the metadata. Preserve any unrecognized v2 or newer record,
	// including an unfamiliar player. Legacy records
	// are never used as instructions to signal a process.
	var decoded struct {
		stateRecord
		Version   stateField[int]           `json:"version"`
		Process   stateField[savedIdentity] `json:"process"`
		Player    stateField[string]        `json:"player"`
		CacheFile stateField[string]        `json:"cache_file"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&decoded) == nil && ensureJSONEOF(decoder) == nil && decoded.Version.seen {
		record := decoded.stateRecord
		record.Version = decoded.Version.value
		record.Process = processIdentity{PID: decoded.Process.value.PID.value, BirthUnixMicros: decoded.Process.value.Birth.value}
		record.Player = decoded.Player.value
		record.CacheFile = decoded.CacheFile.value
		if record.valid() {
			return loadResult{kind: loadCurrent, record: record}, nil
		}
	}
	var header struct {
		Version    json.RawMessage `json:"version"`
		PID        json.RawMessage `json:"pid"`
		Auth       json.RawMessage `json:"auth"`
		Browser    json.RawMessage `json:"browser"`
		BrowserApp json.RawMessage `json:"browser_app"`
		URL        json.RawMessage `json:"url_contains"`
		BaseURL    json.RawMessage `json:"api_base_url"`
		Headers    json.RawMessage `json:"api_headers"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return loadResult{kind: loadMalformed}, nil
	}
	// A custom profile may occupy the default state path. Preserve it
	// even if it has extra fields resembling a legacy playback record.
	if header.Auth != nil || header.Browser != nil || header.BrowserApp != nil ||
		header.URL != nil || header.BaseURL != nil || header.Headers != nil {
		return loadResult{}, fmt.Errorf("%w: config at %s", ErrIncompatibleState, store.path)
	}
	var version int
	if header.Version != nil && json.Unmarshal(header.Version, &version) != nil {
		return loadResult{kind: loadMalformed}, nil
	}
	switch version {
	case 0:
		// Only a record with a PID is eligible for legacy cleanup.
		var pid int
		if json.Unmarshal(header.PID, &pid) != nil || pid <= 0 {
			return loadResult{}, fmt.Errorf("%w: unrecognized file at %s", ErrIncompatibleState, store.path)
		}
		return loadResult{kind: loadLegacy}, nil
	case stateSchemaVersion:
		return loadResult{kind: loadMalformed}, nil
	default:
		return loadResult{}, fmt.Errorf("%w: schema version %d", ErrIncompatibleState, version)
	}
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("multiple JSON values")
	}
	return err
}

// Preserve the kernel's traversal of symlinks before ".." in profile paths.
func playbackStateDir(path string) string {
	dir, _ := filepath.Split(path)
	if dir == "" {
		return "."
	}
	return dir
}

func (store fileStateStore) Save(record stateRecord) error {
	if !record.valid() {
		return errors.New("refusing to save invalid local playback state")
	}
	dir := playbackStateDir(store.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".local-playback-state-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	removeTemp := true
	defer func() {
		if removeTemp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(record); err != nil {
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
	renameFile := store.renameFile
	if renameFile == nil {
		renameFile = os.Rename
	}
	if err := renameFile(tmpPath, store.path); err != nil {
		return err
	}
	removeTemp = false
	return nil
}

func (store fileStateStore) Clear() error {
	err := os.Remove(store.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
