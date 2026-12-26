//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
)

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
	if _, state, err := expired.initialize(true); err == nil || state != NotPublished {
		t.Fatal("expired writer was allowed to initialize a document")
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

func TestInitChecksExistenceAfterWaitingForSessionWrite(t *testing.T) {
	t.Setenv(EnvConfigPath, filepath.Join(t.TempDir(), "config.json"))
	t.Setenv(EnvAPIBaseURL, "")
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		var escaped SessionWriter
		_, err := WithSessionWrite(t.Context(), Config{}, func(current Config, writer SessionWriter) (Config, error) {
			escaped = writer
			go func() { done <- Init(false) }()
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
		if err := <-done; !errors.Is(err, ErrConfigExists) {
			t.Fatalf("concurrent init error = %v, want ErrConfigExists", err)
		}
		if _, publication, err := escaped.ClearAuth(); err == nil || publication != NotPublished {
			t.Fatal("metadata writer still usable after releasing the session lock")
		}
	})
	if saved, err := LoadSaved(); err != nil || saved.Auth == nil || saved.Auth.SessionKey != "active" {
		t.Fatalf("auth missing after init declined an existing document: %v", err)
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
