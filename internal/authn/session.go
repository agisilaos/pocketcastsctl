package authn

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

const ScopeWebPlayer = "webplayer"

// Session carries Pocket Casts API credentials and metadata. Constructing or
// loading it does not imply API verification; Install validates candidates
// before saving them. AccessToken and RefreshToken are secret and must never
// be serialized to the user config.
type Session struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	Scope        string
	ExpiresAt    int64
	AccountID    string
	Email        string
	Method       string
}

// SessionMetadata is safe to use in status and diagnostic output.
type SessionMetadata struct {
	Scope     string
	ExpiresAt int64
	AccountID string
	Email     string
	Method    string
}

// Metadata returns the non-secret metadata of this session.
func (s Session) Metadata() SessionMetadata {
	return SessionMetadata{
		Scope: s.Scope, ExpiresAt: s.ExpiresAt, AccountID: s.AccountID,
		Email: s.Email, Method: s.Method,
	}
}

func (s Session) credentials() Credentials {
	return Credentials{AccessToken: s.AccessToken, RefreshToken: s.RefreshToken}.normalized()
}

func (s Session) normalized() Session {
	s.AccessToken = authutil.NormalizeToken(s.AccessToken)
	s.RefreshToken = strings.TrimSpace(s.RefreshToken)
	s.TokenType = strings.TrimSpace(s.TokenType)
	if s.TokenType == "" {
		s.TokenType = "Bearer"
	}
	s.Scope = strings.TrimSpace(s.Scope)
	s.AccountID = strings.TrimSpace(s.AccountID)
	s.Email = strings.ToLower(strings.TrimSpace(s.Email))
	s.Method = strings.TrimSpace(s.Method)
	if !strings.Contains(s.AccessToken, ".") {
		return s
	}
	metadata := authutil.TokenMetadataFromToken(s.AccessToken)
	if s.AccountID == "" {
		s.AccountID = metadata.AccountID
	}
	if s.Email == "" {
		s.Email = metadata.Email
	}
	if metadata.HasExpiry {
		s.ExpiresAt = metadata.ExpiresAt
	}
	return s
}

func sessionFromCredentials(c Credentials, saved config.AuthConfig) Session {
	// Token identity and expiry take precedence. Decode claims only once,
	// including when a JWT explicitly sets exp to zero.
	s := Session{AccessToken: c.AccessToken, RefreshToken: c.RefreshToken, Scope: saved.Scope, Method: saved.Method, ExpiresAt: saved.ExpiresAt}.normalized()
	if s.AccountID == "" {
		s.AccountID = strings.TrimSpace(saved.AccountID)
	}
	if s.Email == "" {
		s.Email = strings.ToLower(strings.TrimSpace(saved.Email))
	}
	return s
}

func (s Session) refreshDue(now func() time.Time) bool {
	return s.RefreshToken != "" && s.ExpiresAt != 0 && s.ExpiresAt <= now().Add(time.Minute).Unix()
}

func sessionKey(apiBaseURL string, session Session) string {
	return session.normalized().key(apiBaseURL)
}

func (session Session) key(apiBaseURL string) string {
	identity := session.AccountID
	if identity == "" {
		identity = session.Email
	}
	if identity == "" {
		// Without an account, give each install its own Keychain items.
		// Reads and refreshes reuse the key persisted in the profile.
		identity = rand.Text()
	}
	scope := session.Scope
	if scope == "" {
		scope = ScopeWebPlayer
	}
	sum := sha256.Sum256([]byte(config.NormalizeAPIBaseURL(apiBaseURL) + "\x00" + identity + "\x00" + scope))
	return hex.EncodeToString(sum[:])
}

// NeedsAccountConfirmation reports whether replacing the active session could
// switch accounts. Unknown identity is intentionally treated as a switch.
func NeedsAccountConfirmation(currentAccountID, currentEmail string, candidate Session) bool {
	candidate = candidate.normalized()
	currentAccountID = strings.TrimSpace(currentAccountID)
	currentEmail = strings.ToLower(strings.TrimSpace(currentEmail))
	if currentAccountID == "" && currentEmail == "" {
		return true
	}
	if currentAccountID != "" && candidate.AccountID != "" {
		return currentAccountID != candidate.AccountID
	}
	if currentEmail != "" && candidate.Email != "" {
		return currentEmail != candidate.Email
	}
	return true
}
