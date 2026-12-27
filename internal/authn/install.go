package authn

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/upnextcache"
)

func credentialStore(store Store) Store {
	if store != nil {
		return store
	}
	return NewKeyringStore()
}

func savedMetadata(key string, s Session) config.AuthConfig {
	return config.AuthConfig{SessionKey: key, AccountID: s.AccountID, Email: s.Email, Method: s.Method, Scope: s.Scope, ExpiresAt: s.ExpiresAt}
}

// A published change or a failed candidate save may require cleanup after
// caller cancellation. Bound this final operation and retain the writer lock.
func cleanupCredentials(ctx context.Context, store Store, key string) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return store.Delete(cleanup, key)
}

// Install validates a candidate, then serializes credential and metadata writes
// after rechecking the saved key or legacy credential. A different Keychain item is
// retained until the new item and config pointer are saved. Reusing the same key
// replaces its credentials first, so metadata failure can return partial success
// without restoring the previous credentials.
func Install(ctx context.Context, cfg config.Config, store Store, api *API, candidate Session) (config.Config, error) {
	candidate = candidate.normalized()
	if candidate.AccessToken == "" {
		return cfg, errors.New("candidate API session has no access token")
	}
	if api == nil {
		return cfg, errors.New("authentication API is unavailable")
	}
	if err := config.ValidateAuthUpdate(api.BaseURL); err != nil {
		return cfg, err
	}
	validated, err := api.validate(ctx, candidate)
	if err != nil {
		return cfg, fmt.Errorf("validate candidate API session: %w", err)
	}
	return config.WithSessionWrite(ctx, cfg, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
		previous := strings.TrimSpace(current.Auth.SessionKey)
		if previous != strings.TrimSpace(cfg.Auth.SessionKey) ||
			(previous == "" && !authutil.SameLegacyCredential(cfg.APIHeaders, current.APIHeaders)) {
			return current, ErrSessionChanged
		}
		if err := config.ValidateAuthUpdate(api.BaseURL); err != nil {
			return current, err
		}
		return installValidated(ctx, current, writer, credentialStore(store), api.BaseURL, previous, validated)
	})
}

func installValidated(ctx context.Context, current config.Config, writer config.SessionWriter, store Store, issuer, previous string, s Session) (config.Config, error) {
	key := s.key(issuer)
	metadata := savedMetadata(key, s)
	// A different key can already belong to another profile. Unidentified
	// sessions get a fresh random key and need no lookup.
	newPair := key != previous
	if newPair && (s.AccountID != "" || s.Email != "") {
		unlock, err := writer.AcquireInstallLock(ctx)
		if err != nil {
			return current, fmt.Errorf("lock API session install: %w", err)
		}
		defer unlock()
		_, err = store.Load(ctx, key)
		newPair = errors.Is(err, ErrSessionNotFound)
		if err != nil && !newPair {
			return current, fmt.Errorf("check existing API session: %w", err)
		}
	}
	rollback := func(cause error) error {
		if err := cleanupCredentials(ctx, store, key); err != nil {
			return errors.Join(cause, fmt.Errorf("clean up incomplete API session: %w", err))
		}
		return cause
	}
	if err := store.Save(ctx, key, s.credentials()); err != nil {
		if newPair {
			return current, rollback(err)
		}
		if _, interrupted := errors.AsType[*incompleteCredentialPair](err); interrupted {
			upnextcache.Invalidate()
			return current, &PartialPersistenceError{Outcome: InstallCredentialsIncomplete, Err: err}
		}
		return current, err
	}
	updated, publication, err := writer.UpdateAuth(issuer, metadata)
	if publication == config.NotPublished && newPair {
		return current, rollback(fmt.Errorf("save active API session metadata: %w", err))
	}
	defer upnextcache.Invalidate()
	switch publication {
	case config.NotPublished:
		if key != previous {
			return current, &PartialPersistenceError{Outcome: InstallMetadataFailed, Err: err, profileUnchanged: true}
		}
		current.Auth = metadata
		current.APIHeaders = withoutAuthorization(current.APIHeaders)
		return current, &PartialPersistenceError{Outcome: InstallMetadataFailed, Err: err}
	case config.PublishedUnconfirmed:
		return updated, &PartialPersistenceError{Outcome: InstallDurabilityUncertain, Err: err}
	}
	if previous != "" && previous != key {
		if err := cleanupCredentials(ctx, store, previous); err != nil {
			return updated, &PartialPersistenceError{Outcome: InstallCleanupFailed, Err: err}
		}
	}
	return updated, nil
}

// Recheck both items under the writer lock before sending a refresh token
// and again before committing its replacement. Logout and login remain free
// to proceed while the server is responding.
func (m *Manager) checkRotation(ctx context.Context, issuer string, commit func(config.Config, config.SessionWriter, string) (config.Config, error)) error {
	key := strings.TrimSpace(m.cfg.Auth.SessionKey)
	_, err := config.WithSessionWrite(ctx, m.cfg, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
		if key == "" || strings.TrimSpace(current.Auth.SessionKey) != key {
			return current, ErrSessionChanged
		}
		// A concurrent login for the same account may reuse the key.
		before, err := m.opts.Store.Load(ctx, key)
		if errors.Is(err, ErrSessionNotFound) {
			return current, ErrSessionChanged
		}
		if err != nil {
			return current, err
		}
		if before.normalized() != m.resolution.session.credentials() {
			return current, ErrSessionChanged
		}
		if err := config.ValidateAuthUpdate(issuer); err != nil {
			return current, err
		}
		if commit == nil {
			return current, nil
		}
		return commit(current, writer, key)
	})
	return err
}

func (m *Manager) rotate(ctx context.Context, api *API) error {
	if err := config.ValidateAuthUpdate(api.BaseURL); err != nil {
		return err
	}
	if err := m.checkRotation(ctx, api.BaseURL, nil); err != nil {
		return err
	}
	rotated, err := api.refresh(ctx, m.resolution.session)
	if err != nil {
		return fmt.Errorf("refresh API session: %w", err)
	}
	return m.checkRotation(ctx, api.BaseURL, func(current config.Config, writer config.SessionWriter, key string) (config.Config, error) {
		if err := m.opts.Store.Save(ctx, key, rotated.credentials()); err != nil {
			if _, interrupted := errors.AsType[*incompleteCredentialPair](err); interrupted {
				upnextcache.Invalidate()
				partial := &PartialPersistenceError{Outcome: RefreshCredentialsIncomplete, Err: err}
				// Neither the old nor the rotated pair is known to be intact.
				m.resolution = failedResolution(partial)
				return current, partial
			}
			return current, err
		}
		defer upnextcache.Invalidate()
		// Keep the new tokens even if metadata persistence fails.
		m.resolution.session = rotated
		updated, publication, err := writer.UpdateAuth(api.BaseURL, savedMetadata(key, rotated))
		if publication == config.NotPublished {
			return current, &PartialPersistenceError{Outcome: RefreshMetadataFailed, Err: err}
		}
		m.cfg = updated
		if publication == config.PublishedUnconfirmed {
			return updated, &PartialPersistenceError{Outcome: RefreshDurabilityUncertain, Err: err}
		}
		return updated, nil
	})
}

func Logout(ctx context.Context, cfg config.Config, store Store) (config.Config, error) {
	return config.WithSessionWrite(ctx, cfg, func(current config.Config, writer config.SessionWriter) (config.Config, error) {
		return logoutLocked(ctx, current, writer, store)
	})
}

func logoutLocked(ctx context.Context, current config.Config, writer config.SessionWriter, store Store) (config.Config, error) {
	updated, publication, err := writer.ClearAuth()
	if publication == config.NotPublished {
		return current, fmt.Errorf("save logged-out config: %w", err)
	}
	defer upnextcache.Invalidate()
	if publication == config.PublishedUnconfirmed {
		return updated, &PartialPersistenceError{Outcome: LogoutDurabilityUncertain, Err: err}
	}
	if err := cleanupCredentials(ctx, credentialStore(store), current.Auth.SessionKey); err != nil {
		return updated, &PartialPersistenceError{Outcome: LogoutCleanupFailed, Err: err}
	}
	return updated, nil
}
