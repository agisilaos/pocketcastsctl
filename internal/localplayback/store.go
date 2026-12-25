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

// encoding/json normally merges repeated fields, and null leaves an
// existing integer unchanged. Neither is safe for a schema discriminator.
type stateVersion struct {
	value int
	seen  bool
}

func (v *stateVersion) UnmarshalJSON(data []byte) error {
	if v.seen {
		return errors.New("duplicate playback state version")
	}
	v.seen = true
	return json.Unmarshal(data, &v.value)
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
	// just the version. Preserve any unrecognized v2 or newer record,
	// including an unfamiliar player. Legacy records
	// are never used as instructions to signal a process.
	var decoded struct {
		stateRecord
		Version stateVersion `json:"version"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&decoded) == nil && ensureJSONEOF(decoder) == nil && decoded.Version.seen {
		record := decoded.stateRecord
		record.Version = decoded.Version.value
		if record.valid() {
			return loadResult{kind: loadCurrent, record: record}, nil
		}
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return loadResult{kind: loadMalformed}, nil
	}
	switch header.Version {
	case 0:
		return loadResult{kind: loadLegacy}, nil
	case stateSchemaVersion:
		return loadResult{kind: loadMalformed}, nil
	default:
		return loadResult{}, fmt.Errorf("%w: schema version %d", ErrIncompatibleState, header.Version)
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

func (store fileStateStore) Save(record stateRecord) error {
	if !record.valid() {
		return errors.New("refusing to save invalid local playback state")
	}
	dir := filepath.Dir(store.path)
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
