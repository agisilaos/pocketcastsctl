package authn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/retryafter"
	"pocketcastsctl/internal/upnextcache"
)

type API struct {
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time
}

func NewAPI(baseURL string, httpClient *http.Client) *API {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &API{BaseURL: config.RequestBaseURL(baseURL), HTTP: httpClient, Now: time.Now}
}

func (a *API) Login(ctx context.Context, email, password string) (Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return Session{}, errors.New("email and password are required")
	}
	body := struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Scope    string `json:"scope"`
	}{email, password, ScopeWebPlayer}
	session, err := a.exchange(ctx, "/user/login_pocket_casts", body)
	if err != nil {
		return Session{}, err
	}
	session.Email = email
	session.Method = "password"
	session.Scope = ScopeWebPlayer
	return session, nil
}

func (a *API) Refresh(ctx context.Context, current Session) (Session, error) {
	return a.refresh(ctx, current.normalized())
}

func (a *API) refresh(ctx context.Context, current Session) (Session, error) {
	if current.RefreshToken == "" {
		return Session{}, errors.New("active API session has no refresh token")
	}
	scope := current.Scope
	if scope == "" {
		scope = ScopeWebPlayer
	}
	body := struct {
		Grant string `json:"grant_type"`
		Token string `json:"refresh_token"`
		Scope string `json:"scope"`
	}{"refresh_token", current.RefreshToken, scope}
	refreshed, err := a.exchange(ctx, "/user/token", body)
	if err != nil {
		return Session{}, err
	}
	if current.AccountID != "" && refreshed.AccountID != "" && current.AccountID != refreshed.AccountID {
		return Session{}, ErrSessionChanged
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = current.RefreshToken
	}
	if refreshed.AccountID == "" {
		refreshed.AccountID = current.AccountID
	}
	if refreshed.Email == "" {
		refreshed.Email = current.Email
	}
	refreshed.Method = current.Method
	refreshed.Scope = scope
	return refreshed, nil
}

// Verify exercises the read-only route shared by every current API workflow.
func (a *API) Verify(ctx context.Context, session Session) error {
	return a.verify(ctx, session.normalized())
}

func (a *API) verify(ctx context.Context, session Session) error {
	if session.AccessToken == "" {
		return errors.New("API session has no access token")
	}
	httpClient, err := a.directClient()
	if err != nil {
		return err
	}
	client := pocketcasts.New(pocketcasts.Options{
		BaseURL: a.BaseURL,
		Headers: map[string]string{"Authorization": "Bearer " + session.AccessToken},
		HTTP:    httpClient,
	})
	_, err = client.UpNextList(upnextcache.Live(ctx), "0")
	var failure *pocketcasts.HTTPError
	if errors.As(err, &failure) {
		return retryafter.Preserve(err, pocketcasts.NewHTTPError(failure.Status, ""))
	}
	return err
}

// Validate verifies a candidate and uses its refresh token once when the
// access token is stale or rejected without Retry-After. The returned session contains any token
// rotation and is the only value callers should persist.
func (a *API) Validate(ctx context.Context, session Session) (Session, error) {
	return a.validate(ctx, session.normalized())
}

func (a *API) validate(ctx context.Context, s Session) (Session, error) {
	// At most one rotation, either before verification or on rejection.
	// Candidate validation only trusts positive timestamps for proactive refresh.
	if s.ExpiresAt < 0 || !s.refreshDue(a.Now) {
		err := a.verify(ctx, s)
		if err == nil {
			return s, nil
		}
		if s.RefreshToken == "" || !authutil.IsUnauthorizedError(err) || retryafter.Present(err) {
			return Session{}, err
		}
	}
	rotated, err := a.refresh(ctx, s)
	if err != nil {
		return Session{}, err
	}
	if err := a.verify(ctx, rotated); err != nil {
		return Session{}, err
	}
	return rotated, nil
}

// Never replay passwords, refresh tokens or verification headers at a
// redirected destination. Leave the caller's HTTP client untouched.
func (a *API) directClient() (*http.Client, error) {
	if a.BaseURL == "" {
		return nil, errors.New("API base URL must not be blank")
	}
	// Guard before constructing the URL. Otherwise the appended endpoint
	// becomes data on a different route and url.Error can echo the query.
	if strings.ContainsAny(a.BaseURL, "?#") {
		return nil, errors.New("authentication API base must not include a query or fragment")
	}
	client := http.Client{Timeout: 15 * time.Second}
	if a.HTTP != nil {
		client = *a.HTTP
	}

	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = authTransport{transport}
	return &client, nil
}

type authTransport struct{ http.RoundTripper }

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r, err := t.RoundTripper.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errors.New("missing authentication response")
	}
	if r.StatusCode < 400 && (r.StatusCode < 200 || r.StatusCode >= 300 || r.StatusCode == http.StatusPartialContent || len(r.Header.Values("Content-Range")) != 0) {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, fmt.Errorf("unexpected authentication response (HTTP %d)", r.StatusCode)
	}
	if r.StatusCode < 300 && r.Body != nil {
		r.Body = authResponseBody{r.Body, r}
	}
	return r, nil
}

// net/http fills trailers at EOF. Reject a partial response here so token
// exchange and verification share the check regardless of queue parsing.
type authResponseBody struct {
	io.ReadCloser
	response *http.Response
}

func (b authResponseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF && len(b.response.Trailer.Values("Content-Range")) != 0 {
		return n, errors.New("partial authentication response")
	}
	return n, err
}

func (a *API) exchange(ctx context.Context, path string, payload any) (Session, error) {
	client, err := a.directClient()
	if err != nil {
		return Session{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Session{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.GetBody = nil
	resp, err := client.Do(req)
	if err != nil {
		return Session{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		// Never surface echoed credentials or server-supplied diagnostic text.
		return Session{}, pocketcasts.NewHTTPError(resp.StatusCode, "")
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return Session{}, err
	}
	if len(body) > limit {
		return Session{}, errors.New("authentication response exceeds size limit")
	}
	return decodeTokenResponse(body, a.Now())
}

func decodeTokenResponse(raw []byte, now time.Time) (Session, error) {
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		return Session{}, errors.New("invalid token response")
	}
	session := Session{
		AccessToken:  firstString(object, "accessToken", "access_token"),
		RefreshToken: firstString(object, "refreshToken", "refresh_token"),
		TokenType:    firstString(object, "tokenType", "token_type"),
		Scope:        firstString(object, "scope"),
		AccountID:    firstString(object, "userId", "user_id", "accountId", "account_id", "uuid", "sub"),
		Email:        firstString(object, "email"),
	}
	if session.AccessToken == "" {
		return Session{}, errors.New("token response did not contain an access token")
	}
	if session.AccountID != "" {
		if id, _ := authutil.TokenIdentityFromToken(session.AccessToken); id != "" && id != session.AccountID {
			return Session{}, ErrSessionChanged
		}
	}
	expiresIn, err := tokenLifetime(object)
	if err != nil {
		return Session{}, err
	}
	if expiresIn > 0 {
		session.ExpiresAt = now.Add(time.Duration(expiresIn) * time.Second).Unix()
	}
	return session.normalized(), nil
}

func firstString(object map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := object[key]
		if !ok {
			continue
		}
		switch value := value.(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func tokenLifetime(object map[string]any) (int64, error) {
	const maxSeconds = int64((1<<63 - 1) / time.Second)
	for _, key := range []string{"expiresIn", "expires_in"} {
		switch value := object[key].(type) {
		case float64:
			if value > float64(maxSeconds) || value < -float64(maxSeconds) {
				return 0, errors.New("invalid token lifetime")
			}
			return int64(value), nil
		case string:
			seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if errors.Is(err, strconv.ErrRange) || seconds > maxSeconds || seconds < -maxSeconds {
				return 0, errors.New("invalid token lifetime")
			}
			if err == nil {
				return seconds, nil
			}
		}
	}
	return 0, nil
}
