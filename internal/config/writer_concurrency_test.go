//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
)

func TestSessionWriterFollowsSamePathAsLoad(t *testing.T) {
	dir, target := t.TempDir(), t.TempDir()
	t.Chdir(dir)
	child := filepath.Join(target, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(child, "link"); err != nil {
		t.Fatal(err)
	}
	const other = `{"auth":{"session_key":"other"}}`
	if err := os.WriteFile("config.json", []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	// The kernel follows link first. Cleaning ".." in advance selects dir.
	for _, path := range []string{"link/../config.json", dir + "/link/../config.json"} {
		t.Run(path, func(t *testing.T) {
			t.Setenv(EnvConfigPath, path)
			if err := os.WriteFile(filepath.Join(target, "config.json"), []byte(`{"auth":{"session_key":"selected"}}`), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load()
			if err != nil || cfg.Auth.SessionKey != "selected" {
				t.Fatalf("load did not select the symlink profile: %v", err)
			}
			_, err = WithSessionWrite(t.Context(), cfg, func(current Config, w SessionWriter) (Config, error) {
				if current.Auth.SessionKey != cfg.Auth.SessionKey {
					t.Fatal("writer opened a different profile from Load")
				}
				updated, _, err := w.ClearAuth()
				return updated, err
			})
			if err != nil {
				t.Fatal(err)
			}
			if saved, err := LoadSaved(); err != nil || saved.Auth != nil {
				t.Fatalf("selected profile was not cleared: %v", err)
			}
			if data, err := os.ReadFile("config.json"); err != nil || string(data) != other {
				t.Fatalf("unrelated config changed: %v", err)
			}
		})
	}
}

func TestBrowserUpdateRejectsDirectorySuffix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const original = `{"browser":"safari"}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"/", "/.", "/unused/.."} {
		t.Setenv(EnvConfigPath, path+suffix)
		if _, err := UpdateBrowser(BrowserUpdate{}); err == nil {
			t.Errorf("browser update accepted a file with suffix %q", suffix)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != original {
			t.Fatalf("browser update overwrote the file for suffix %q: %v", suffix, err)
		}
	}
}

func TestSessionWriterKeepsLockedProfile(t *testing.T) {
	first := filepath.Join(t.TempDir(), "first.json")
	other := filepath.Join(t.TempDir(), "other.json")
	t.Setenv(EnvConfigPath, first)
	writeRawConfig(t, `{"auth":{"session_key":"active"}}`)
	var expired *lockedWriter
	_, err := filesystemWriter().withLock(t.Context(), Config{}, func(writer *lockedWriter) (Config, error) {
		expired = writer
		t.Setenv(EnvConfigPath, other)
		updated, _, err := writer.ClearAuth()
		return updated, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote outside the locked profile, stat error = %v", err)
	}
	t.Setenv(EnvConfigPath, first)
	if _, found := readRawConfig(t)["auth"]; found {
		t.Fatal("original profile was not updated")
	}
	if _, state, err := expired.updateBrowser(BrowserUpdate{}); err == nil || state != NotPublished {
		t.Fatal("expired writer was allowed to update a document")
	}
}

func TestBrowserUpdateCannotRestoreClearedAuth(t *testing.T) {
	t.Setenv(EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	writeRawConfig(t, `{"auth":{"session_key":"active"},"api_headers":{"Authorization":"Bearer legacy","Other":"keep"},"future":true}`)

	synctest.Test(t, func(t *testing.T) {
		// Pause after reading the old auth fields, immediately before publication.
		writer := filesystemWriter()
		rename := writer.rename
		ready, resume := make(chan struct{}), make(chan struct{})
		writer.rename = func(oldPath, newPath string) error {
			close(ready)
			<-resume
			return rename(oldPath, newPath)
		}
		browserDone, logoutDone := make(chan error, 1), make(chan error, 1)
		go func() {
			browser := "safari"
			_, err := writer.updateBrowser(BrowserUpdate{Browser: &browser})
			browserDone <- err
		}()
		select {
		case <-ready:
		case err := <-browserDone:
			t.Fatalf("browser update ended before rename: %v", err)
		}
		go func() {
			_, err := ClearAuth()
			logoutDone <- err
		}()
		synctest.Wait()
		close(resume)
		if err := <-browserDone; err != nil {
			t.Fatal(err)
		}
		if err := <-logoutDone; err != nil {
			t.Fatal(err)
		}
	})
	doc := readRawConfig(t)
	headers := doc["api_headers"].(map[string]any)
	if _, exists := doc["auth"]; exists || len(headers) != 1 || headers["Other"] != "keep" {
		t.Fatal("concurrent browser update restored credentials or discarded unrelated headers")
	}
	if doc["browser"] != "safari" || doc["future"] != true {
		t.Fatal("concurrent logout discarded browser settings or unknown fields")
	}
}

func TestBrowserUpdatePreservesNewSessionAfterWaiting(t *testing.T) {
	t.Setenv(EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(EnvAPIBaseURL, "")
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		var escaped SessionWriter
		_, err := WithSessionWrite(t.Context(), Config{}, func(current Config, writer SessionWriter) (Config, error) {
			escaped = writer
			go func() { browser := "safari"; _, err := UpdateBrowser(BrowserUpdate{Browser: &browser}); done <- err }()
			synctest.Wait()
			updated, publication, err := writer.UpdateAuth(current.APIBaseURL, AuthConfig{SessionKey: "active"})
			if publication != PublishedDurable {
				t.Errorf("publication = %d, want durable", publication)
			}
			return updated, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("concurrent browser update failed: %v", err)
		}
		if _, publication, err := escaped.ClearAuth(); err == nil || publication != NotPublished {
			t.Fatal("metadata writer still usable after releasing the session lock")
		}
	})
	if saved, err := LoadSaved(); err != nil || saved.Auth == nil || saved.Auth.SessionKey != "active" || saved.Browser == nil || *saved.Browser != "safari" {
		t.Fatalf("browser setting or auth missing after concurrent update: %v", err)
	}
}

func TestSessionWriterPublicationBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		want    Publication
		wantKey string
	}{
		{"rename failed", NotPublished, "old"},
		{"directory sync failed", PublishedUnconfirmed, "new"},
		{"durable", PublishedDurable, "new"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
			writeRawConfig(t, `{"auth":{"session_key":"old"}}`)
			w := filesystemWriter()
			switch tc.want {
			case NotPublished:
				w.rename = func(string, string) error { return errors.New("rename failed") }
			case PublishedUnconfirmed:
				w.syncDir = func(string) error { return errors.New("sync failed") }
			}
			updated, err := w.withLock(t.Context(), Config{}, func(writer *lockedWriter) (Config, error) {
				cfg, publication, err := writer.UpdateAuth(Default().APIBaseURL, AuthConfig{SessionKey: "new"})
				if publication != tc.want {
					t.Errorf("publication = %d, want %d", publication, tc.want)
				}
				return cfg, err
			})
			if (err == nil) != (tc.want == PublishedDurable) || errors.Is(err, ErrDurabilityUncertain) != (tc.want == PublishedUnconfirmed) {
				t.Fatalf("publication error = %v", err)
			}
			if (updated.Auth.SessionKey == "new") != (tc.want != NotPublished) {
				t.Fatal("returned config did not match publication")
			}
			if saved, err := LoadSaved(); err != nil || saved.Auth == nil || saved.Auth.SessionKey != tc.wantKey {
				t.Fatalf("unexpected saved session after publication: %v", err)
			}
		})
	}
}
