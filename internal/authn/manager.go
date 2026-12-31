package authn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

type Source = authutil.Source

const (
	SourceNone        = authutil.SourceNone
	SourceEnvironment = authutil.SourceEnvironment
	SourceKeychain    = authutil.SourceKeychain
	SourceLegacy      = authutil.SourceLegacy
)

type resolutionState uint8

const (
	unresolved resolutionState = iota
	resolved
	resolutionFailed
)

type credentialResolution struct {
	state   resolutionState
	source  Source
	session Session
	err     error
}

func failedResolution(err error) credentialResolution {
	return credentialResolution{state: resolutionFailed, source: SourceNone, err: err}
}

type sessionAccess uint8

const (
	metadataOnly sessionAccess = iota
	cachedToken
	refreshWhenDue
	refreshRequired
)

var (
	ErrNotConfigured         = errors.New("API authentication is not configured")
	ErrCredentialUnavailable = errors.New("active Keychain session is unavailable")
	ErrSessionChanged        = errors.New("the saved API session changed while this command was running; retry the command")
)

type ManagerOptions struct {
	Store Store
	HTTP  *http.Client
	Now   func() time.Time
}

// Manager resolves credentials in deterministic precedence order and owns
// refresh-token rotation for one command process.
type Manager struct {
	// A command shares a single resolution and serializes rotations. Waiters
	// can abandon a blocked Keychain prompt without interrupting its owner.
	mu         sync.Mutex
	busy       bool
	wake       chan struct{}
	cfg        config.Config
	opts       ManagerOptions
	resolution credentialResolution
}

func NewManager(cfg config.Config, opts ManagerOptions) *Manager {
	opts.Store = credentialStore(opts.Store)
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Manager{cfg: cfg, opts: opts}
}

func NewPocketCastsClient(cfg config.Config, opts ManagerOptions) (*pocketcasts.Client, *Manager) {
	manager := NewManager(cfg, opts)
	return pocketcasts.New(pocketcasts.Options{
		BaseURL:     cfg.APIBaseURL,
		Headers:     withoutAuthorization(cfg.APIHeaders),
		HTTP:        opts.HTTP,
		TokenSource: manager,
	}), manager
}

// Allocate a wakeup channel only on contention. Never hold mu over I/O.
func (m *Manager) enter(ctx context.Context, access sessionAccess) error {
	for {
		m.mu.Lock()
		// A completed probe can still report cached metadata after its deadline.
		if err := ctx.Err(); err != nil && !(access == metadataOnly && !m.busy && m.resolution.state != unresolved) {
			m.mu.Unlock()
			return err
		}
		if !m.busy {
			m.busy = true
			m.mu.Unlock()
			return nil
		}
		if m.wake == nil {
			m.wake = make(chan struct{})
		}
		wake := m.wake
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

func (m *Manager) leave() {
	m.mu.Lock()
	m.busy = false
	if m.wake != nil {
		close(m.wake)
		m.wake = nil
	}
	m.mu.Unlock()
}

func (m *Manager) AccessToken(ctx context.Context) (string, error) {
	return m.token(ctx, refreshWhenDue)
}

// ResolvedAccessToken reuses this command's credential after a successful
// authenticated read. Optional follow-up requests must never initiate a
// credential lookup, refresh, or persistence operation.
func (m *Manager) ResolvedAccessToken(ctx context.Context) (string, error) {
	return m.token(ctx, cachedToken)
}

func (m *Manager) ForceRefresh(ctx context.Context) (string, error) {
	return m.token(ctx, refreshRequired)
}

func (m *Manager) token(ctx context.Context, access sessionAccess) (string, error) {
	if err := m.enter(ctx, access); err != nil {
		return "", err
	}
	defer m.leave()
	if access == cachedToken {
		switch m.resolution.state {
		case resolved:
			return m.resolution.session.AccessToken, nil
		case resolutionFailed:
			return "", m.resolution.err
		default:
			return "", ErrNotConfigured
		}
	}
	if err := m.resolve(ctx); err != nil {
		return "", err
	}
	if m.resolution.source != SourceKeychain {
		if access == refreshRequired {
			return "", fmt.Errorf("%w: %s credentials", pocketcasts.ErrTokenNotRefreshable, m.resolution.source)
		}
	} else if access == refreshRequired && m.resolution.session.RefreshToken == "" {
		return "", fmt.Errorf("%w: active API session has no refresh token", pocketcasts.ErrTokenNotRefreshable)
	} else if access == refreshRequired || m.resolution.session.refreshDue(m.opts.Now) {
		api := NewAPI(m.cfg.APIBaseURL, m.opts.HTTP)
		api.Now = m.opts.Now
		if err := m.rotate(ctx, api); err != nil {
			if errors.Is(err, ErrSessionChanged) {
				// Never reuse a displaced token or switch accounts mid-command.
				m.resolution = failedResolution(ErrSessionChanged)
			}
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return m.resolution.session.AccessToken, nil
}

// ResolvedSession observes the source and non-secret metadata of configured credentials.
type ResolvedSession struct {
	Source Source
	SessionMetadata
}

// Snapshot reads local credential state without performing network I/O or
// refreshing an expired access token. Success means credentials are configured;
// failures return SourceNone and no session metadata.
func (m *Manager) Snapshot(ctx context.Context) (ResolvedSession, error) {
	if err := m.enter(ctx, metadataOnly); err != nil {
		return ResolvedSession{Source: SourceNone}, err
	}
	defer m.leave()
	if err := m.resolve(ctx); err != nil {
		return ResolvedSession{Source: SourceNone}, err
	}
	return ResolvedSession{Source: m.resolution.source, SessionMetadata: m.resolution.session.Metadata()}, nil
}

// Cache completed resolutions, including definitive failures. Cancellation
// leaves the next caller free to attempt its own lookup.
func (m *Manager) resolve(ctx context.Context) error {
	if m.resolution.state != unresolved {
		return m.resolution.err
	}
	result := resolveSession(ctx, m.cfg, m.opts.Store)
	if err := ctx.Err(); err != nil {
		return err
	}
	m.resolution = result
	return result.err
}

func resolveSession(ctx context.Context, cfg config.Config, store Store) credentialResolution {
	source, token := authutil.ConfiguredCredential(cfg)
	var session Session
	switch source {
	case SourceEnvironment:
		session = Session{AccessToken: token, Method: "environment"}.normalized()
	case SourceKeychain:
		credentials, err := store.Load(ctx, strings.TrimSpace(cfg.Auth.SessionKey))
		if err != nil {
			return failedResolution(fmt.Errorf("%w: %v", ErrCredentialUnavailable, err))
		}
		session = sessionFromCredentials(credentials, cfg.Auth)
		if session.AccessToken == "" {
			return failedResolution(fmt.Errorf("%w: API session in Keychain has no access token", ErrCredentialUnavailable))
		}
	case SourceLegacy:
		session = Session{AccessToken: token, Method: "legacy-config"}.normalized()
	case authutil.SourceConflict:
		return failedResolution(&authutil.ConflictingAuthorizationError{})
	default:
		return failedResolution(ErrNotConfigured)
	}
	return credentialResolution{state: resolved, source: source, session: session}
}

func withoutAuthorization(headers map[string]string) map[string]string {
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		if strings.EqualFold(strings.TrimSpace(key), "Authorization") {
			continue
		}
		out[key] = value
	}
	return out
}

// PlaybackScope returns an opaque account and issuer binding for a successful
// authenticated queue read. Call only on the manager used for that request.
// Never initiate a credential lookup or use an email or profile label as proof.
func (m *Manager) PlaybackScope(ctx context.Context) string {
	if err := m.enter(ctx, metadataOnly); err != nil {
		return ""
	}
	defer m.leave()
	r := m.resolution
	if r.state != resolved || r.source != SourceKeychain {
		return ""
	}
	id := authutil.TokenMetadataFromToken(r.session.AccessToken).AccountID
	if id == "" || id != m.cfg.Auth.AccountID || id != r.session.AccountID {
		return ""
	}
	key := r.session.key(m.cfg.APIBaseURL)
	if key != m.cfg.Auth.SessionKey {
		return ""
	}
	return key
}
