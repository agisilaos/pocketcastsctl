package localplayback

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileStateStoreRoundTripUsesStrictVersionedIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "state.json")
	store := fileStateStore{path: path}
	record := testStateRecord(processIdentity{PID: 1234, BirthUnixMicros: 9_876_543})
	record.CacheFile = "/cache/pocketcastsctl-a.mp3"

	if err := store.Save(record); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.kind != loadCurrent || loaded.record.Process != record.Process || loaded.record.Title != record.Title {
		t.Fatalf("Load() = %+v, want %+v", loaded, record)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"command", "audio_url", "paused", "https://"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("state contains forbidden field/value %q: %s", forbidden, data)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("state mode = %o, want 600", got)
	}
}

func TestFileStateStoreClassifiesMigrationAndCompatibility(t *testing.T) {
	valid := `{
  "version": 1,
  "process": {"pid": 12, "birth_unix_micros": 34},
  "player": "mpv",
  "launched_at": "2025-01-01T00:00:00Z"
}`
	for _, test := range []struct {
		name    string
		data    string
		kind    loadKind
		wantErr error
	}{
		{name: "duplicate version", data: strings.Replace(valid, `"version": 1`, `"version": 3,"Version":1`, 1), kind: loadMalformed},
		{name: "missing", kind: loadMissing},
		{name: "profile with extra fields", data: `{"version":1,"auth":{},"pid":12}`, wantErr: ErrIncompatibleState},
		{name: "legacy PID only", data: `{"pid":12}`, kind: loadLegacy},
		{name: "malformed JSON", data: `{oops`, kind: loadMalformed},
		{name: "trailing whitespace", data: valid + " \n", kind: loadCurrent},
		{name: "second object", data: valid + `{}`, kind: loadMalformed},
		{name: "trailing null", data: valid + ` null`, kind: loadMalformed},
		{name: "trailing garbage", data: valid + "!", kind: loadMalformed},
		{name: "unknown field", data: strings.Replace(valid, `"player": "mpv",`, `"player": "mpv", "extra": true,`, 1), kind: loadMalformed},
		{name: "invalid current record", data: strings.Replace(valid, `"pid": 12`, `"pid": 0`, 1), kind: loadMalformed},
		{name: "unknown stream player", data: strings.Replace(valid, `"version": 1`, `"version": 2`, 1), wantErr: ErrIncompatibleState},
		{name: "future version", data: strings.Replace(valid, `"version": 1`, `"version": 3`, 1), wantErr: ErrIncompatibleState},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			if test.data != "" {
				if err := os.WriteFile(path, []byte(test.data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			loaded, err := (fileStateStore{path: path}).Load()
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Load() error = %v, want %v", err, test.wantErr)
			}
			if test.wantErr == nil && loaded.kind != test.kind {
				t.Fatalf("Load() kind = %v, want %v", loaded.kind, test.kind)
			}
		})
	}
}

func TestFileStateStoreRejectsInvalidSaveAndClearsIdempotently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store := fileStateStore{path: path}
	if err := store.Save(stateRecord{Version: stateSchemaVersion, LaunchedAt: time.Now()}); err == nil {
		t.Fatal("Save() succeeded for invalid record")
	}
	if err := store.Clear(); err != nil {
		t.Fatalf("Clear(missing) error = %v", err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Clear(); err != nil {
		t.Fatalf("Clear(existing) error = %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state still exists: %v", err)
	}
}

func TestFileStateStoreFailedRenamePreservesPreviousStateAndRemovesTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	store := fileStateStore{path: path}
	original := testStateRecord(processIdentity{PID: 1234, BirthUnixMicros: 1000})
	if err := store.Save(original); err != nil {
		t.Fatalf("Save(original) error = %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	renameErr := errors.New("injected rename failure")
	failingStore := fileStateStore{
		path: path,
		renameFile: func(string, string) error {
			return renameErr
		},
	}
	replacement := testStateRecord(processIdentity{PID: 5678, BirthUnixMicros: 2000})
	if err := failingStore.Save(replacement); !errors.Is(err, renameErr) {
		t.Fatalf("Save(replacement) error = %v, want rename failure", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatalf("state changed after failed rename:\n%s", after)
	}
	temporaryFiles, err := filepath.Glob(filepath.Join(dir, ".local-playback-state-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(temporaryFiles) != 0 {
		t.Fatalf("temporary state files remain: %v", temporaryFiles)
	}
}

func TestAmbiguousVersionCannotAuthorizeSignals(t *testing.T) {
	store := fileStateStore{path: filepath.Join(t.TempDir(), "state")}
	for _, player := range []string{"mpv", "audioqueue"} {
		r := testStateRecord(processIdentity{PID: 123, BirthUnixMicros: 456})
		r.Player = player
		if player == "audioqueue" {
			r.Version = streamStateVersion
		}
		if err := store.Save(r); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(store.path)
		if err != nil {
			t.Fatal(err)
		}
		data = append(bytes.TrimSuffix(bytes.TrimSpace(data), []byte("}")), []byte(`,"VERSION":null}`)...)
		if err := os.WriteFile(store.path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if loaded, err := store.Load(); err == nil && loaded.kind == loadCurrent {
			t.Errorf("accepted ambiguous %s record", player)
		}
	}
}

func TestAmbiguousNativeStateCannotAuthorizeSignals(t *testing.T) {
	const process = `"process":{"pid":42,"birth_unix_micros":100}`
	for _, fields := range []string{
		process + `,"PROCESS":{"pid":43}`,
		`"process":{"pid":42,"PID":43,"birth_unix_micros":100}`,
		`"process":{"pid":42,"birth_unix_micros":100,"BIRTH_UNIX_MICROS":null}`,
		process + `,"PLAYER":"mpv"`,
		process + `,"cache_file":"unexpected","Cache_File":""`,
	} {
		store := fileStateStore{path: filepath.Join(t.TempDir(), "state")}
		data := []byte(`{"version":2,` + fields + `,"player":"audioqueue","launched_at":"2025-01-01T00:00:00Z"}`)
		if err := os.WriteFile(store.path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); !errors.Is(err, ErrIncompatibleState) {
			t.Errorf("ambiguous %s: %v", fields, err)
		}
	}
}
