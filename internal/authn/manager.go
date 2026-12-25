package authn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

type Source string

const (
	SourceNone        Source = "none"
	SourceEnvironment Source = "environment"
	SourceKeychain    Source = "keychain"
	SourceLegacy      Source = "legacy_config"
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
	mu      sync.Mutex
	busy    bool
	wake    chan struct{}
	cfg     config.Config
	opts    ManagerOptions
	session Session
	source  Source
	loadErr error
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
func (m *Manager) enter(ctx context.Context, metadataOnly bool) error {
	for {
		m.mu.Lock()
		// A completed probe can still report cached metadata after its deadline.
		if err := ctx.Err(); err != nil && !(metadataOnly && !m.busy && m.source != "") {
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
	return m.token(ctx, false)
}

// ResolvedAccessToken reuses this command's credential after a successful
// authenticated read. Optional follow-up requests must never initiate a
// credential lookup, refresh, or persistence operation.
func (m *Manager) ResolvedAccessToken(ctx context.Context) (string, error) {
	if err := m.enter(ctx, false); err != nil {
		return "", err
	}
	defer m.leave()
	if m.loadErr != nil {
		return "", m.loadErr
	}
	if m.session.AccessToken == "" {
		return "", ErrNotConfigured
	}
	return m.session.AccessToken, nil
}

func (m *Manager) ForceRefresh(ctx context.Context) (string, error) {
	return m.token(ctx, true)
}

func (m *Manager) token(ctx context.Context, force bool) (string, error) {
	if err := m.enter(ctx, false); err != nil {
		return "", err
	}
	defer m.leave()
	if err := m.resolve(ctx); err != nil {
		return "", err
	}
	if m.source != SourceKeychain {
		if force {
			return "", fmt.Errorf("%w: %s credentials", pocketcasts.ErrTokenNotRefreshable, m.source)
		}
	} else if force || m.session.refreshDue(m.opts.Now) {
		api := NewAPI(m.cfg.APIBaseURL, m.opts.HTTP)
		api.Now = m.opts.Now
		if err := m.rotate(ctx, api); err != nil {
			if errors.Is(err, ErrSessionChanged) {
				// Never reuse a displaced token or switch accounts mid-command.
				m.session, m.source, m.loadErr = Session{}, SourceNone, ErrSessionChanged
			}
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return m.session.AccessToken, nil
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
	if err := m.enter(ctx, true); err != nil {
		return ResolvedSession{Source: SourceNone}, err
	}
	defer m.leave()
	if err := m.resolve(ctx); err != nil {
		return ResolvedSession{Source: SourceNone}, err
	}
	return ResolvedSession{Source: m.source, SessionMetadata: m.session.Metadata()}, nil
}

func (m *Manager) Warning() string {
	_ = m.enter(context.Background(), true)
	defer m.leave()
	if m.source == SourceLegacy {
		return "legacy plaintext Authorization config is deprecated; run `pocketcastsctl auth login` or `pocketcastsctl auth import-browser`"
	}
	return ""
}

// Empty source means unresolved. Cache both success and definitive failure,
// but a caller's cancellation must not poison the next caller.
func (m *Manager) resolve(ctx context.Context) error {
	if m.source != "" {
		return m.loadErr
	}
	session, source, err := resolveSession(ctx, m.cfg, m.opts.Store)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.session, m.source, m.loadErr = session, source, err
	return err
}

func resolveSession(ctx context.Context, cfg config.Config, store Store) (Session, Source, error) {
	if token := authutil.NormalizeToken(os.Getenv(config.EnvAccessToken)); token != "" {
		return Session{AccessToken: token, Method: "environment"}.normalized(), SourceEnvironment, nil
	}
	if key := strings.TrimSpace(cfg.Auth.SessionKey); key != "" {
		credentials, err := store.Load(ctx, key)
		if err != nil {
			return Session{}, SourceNone, fmt.Errorf("%w: %v", ErrCredentialUnavailable, err)
		}
		session := sessionFromCredentials(credentials, cfg.Auth)
		if session.AccessToken == "" {
			return Session{}, SourceNone, fmt.Errorf("%w: API session in Keychain has no access token", ErrCredentialUnavailable)
		}
		return session, SourceKeychain, nil
	}
	if token := legacyAuthorization(cfg.APIHeaders); token != "" {
		return Session{AccessToken: token, Method: "legacy-config"}.normalized(), SourceLegacy, nil
	}
	return Session{}, SourceNone, ErrNotConfigured
}

func legacyAuthorization(headers map[string]string) string {
	for key, value := range headers {
		if strings.EqualFold(strings.TrimSpace(key), "Authorization") {
			return authutil.NormalizeToken(value)
		}
	}
	return ""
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
