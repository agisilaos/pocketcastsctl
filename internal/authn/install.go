package authn

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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

// Validation and token exchange happen before this critical section. Every
// writer reloads under the same directory lock, including logout.
func withSavedSession(ctx context.Context, fallback config.Config, write func(config.Config) (config.Config, error)) (config.Config, error) {
	release, err := acquirePersistenceLock(ctx)
	if err != nil {
		return fallback, err
	}
	defer release()
	current, err := config.Load()
	if err != nil {
		return fallback, err
	}
	if err := ctx.Err(); err != nil {
		return fallback, err
	}
	defer upnextcache.Invalidate()
	return write(current)
}

// Install validates a candidate, then serializes credential and metadata writes
// after rechecking the saved session key. A different previous Keychain item is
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
	return withSavedSession(ctx, cfg, func(current config.Config) (config.Config, error) {
		previous := strings.TrimSpace(current.Auth.SessionKey)
		if previous != strings.TrimSpace(cfg.Auth.SessionKey) {
			return current, ErrSessionChanged
		}
		if err := config.ValidateAuthUpdate(api.BaseURL); err != nil {
			return current, err
		}
		return installValidated(ctx, current, credentialStore(store), api.BaseURL, previous, validated)
	})
}

func installValidated(ctx context.Context, current config.Config, store Store, issuer, previous string, s Session) (config.Config, error) {
	key := s.key(issuer)
	metadata := savedMetadata(key, s)
	// Only a new, unreferenced pair may be rolled back. After rename even a
	// durability error can mean the new pair is already in use.
	rollback := func(cause error) error {
		if key == previous {
			return cause
		}
		// Save can be interrupted between the two item writes. Keep the
		// directory lock while cleaning up, even if the caller cancelled.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := store.Delete(cleanup, key); err != nil {
			return errors.Join(cause, fmt.Errorf("clean up incomplete API session: %w", err))
		}
		return cause
	}
	if err := store.Save(ctx, key, s.credentials()); err != nil {
		return current, rollback(err)
	}
	updated, err := config.UpdateAuth(issuer, metadata)
	switch {
	case errors.Is(err, config.ErrDurabilityUncertain):
		return updated, fmt.Errorf("API session installed, but config durability could not be confirmed: %w", err)
	case err != nil && key == previous:
		current.Auth = metadata
		current.APIHeaders = withoutAuthorization(current.APIHeaders)
		return current, fmt.Errorf("API session installed, but active session metadata could not be updated: %w", err)
	case err != nil:
		return current, rollback(fmt.Errorf("save active API session metadata: %w", err))
	}
	if previous != "" && previous != key {
		if err := store.Delete(ctx, previous); err != nil {
			return updated, fmt.Errorf("API session installed, but old Keychain cleanup failed: %w", err)
		}
	}
	return updated, nil
}

// Recheck both items under the writer lock before sending a refresh token
// and again before committing its replacement. Logout and login remain free
// to proceed while the server is responding.
func (m *Manager) checkRotation(ctx context.Context, issuer string, commit func(config.Config, string) (config.Config, error)) error {
	key := strings.TrimSpace(m.cfg.Auth.SessionKey)
	_, err := withSavedSession(ctx, m.cfg, func(current config.Config) (config.Config, error) {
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
		if before.normalized() != m.session.credentials() {
			return current, ErrSessionChanged
		}
		if err := config.ValidateAuthUpdate(issuer); err != nil {
			return current, err
		}
		if commit == nil {
			return current, nil
		}
		return commit(current, key)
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
	rotated, err := api.refresh(ctx, m.session)
	if err != nil {
		return fmt.Errorf("refresh API session: %w", err)
	}
	return m.checkRotation(ctx, api.BaseURL, func(current config.Config, key string) (config.Config, error) {
		if err := m.opts.Store.Save(ctx, key, rotated.credentials()); err != nil {
			return current, err
		}
		// Keep the new tokens even if metadata persistence fails.
		m.session = rotated
		updated, err := config.UpdateAuth(api.BaseURL, savedMetadata(key, rotated))
		if err == nil || errors.Is(err, config.ErrDurabilityUncertain) {
			m.cfg = updated
		}
		if err != nil {
			return updated, fmt.Errorf("refreshed tokens were saved, but session metadata could not be updated: %w", err)
		}
		return updated, nil
	})
}

func Logout(ctx context.Context, cfg config.Config, store Store) (config.Config, error) {
	return withSavedSession(ctx, cfg, func(current config.Config) (config.Config, error) {
		updated, err := config.ClearAuth()
		if errors.Is(err, config.ErrDurabilityUncertain) {
			return updated, fmt.Errorf("logged out, but config durability could not be confirmed: %w", err)
		}
		if err != nil {
			return current, fmt.Errorf("save logged-out config: %w", err)
		}
		if err := credentialStore(store).Delete(ctx, current.Auth.SessionKey); err != nil {
			return updated, fmt.Errorf("logged out, but Keychain cleanup failed: %w", err)
		}
		return updated, nil
	})
}
