// Package upnextcache provides short-lived, authenticated display snapshots.
// It never resolves credentials or decides which commands can tolerate stale data.
package upnextcache

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/authutil"
	"pocketcastsctl/internal/config"
)

const (
	lifetime  = 5 * time.Second
	maxBody   = 2 << 20
	listing   = "list"
	dashboard = "now"
)

type permission struct{}
type scope struct {
	profile, source, session, account string
	expires                           int64
}

// ReadOnly is an explicit grant for one CLI display operation. The environment
// alone never makes a client, a verification probe or a mutation cacheable.
func ReadOnly(ctx context.Context, cfg config.Config) context.Context {
	if os.Getenv("POCKETCASTS_UP_NEXT_CACHE") != "1" {
		return ctx
	}
	profile, err := filepath.Abs(config.Path())
	if err != nil {
		return ctx
	}
	s := scope{profile: profile, source: "legacy"}
	if authutil.NormalizeToken(os.Getenv(config.EnvAccessToken)) != "" {
		s.source = "environment"
	} else if cfg.Auth.SessionKey != "" {
		s.source = "keychain"
		s.session = cfg.Auth.SessionKey
		s.account = cfg.Auth.AccountID
		s.expires = cfg.Auth.ExpiresAt
	}
	return context.WithValue(ctx, permission{}, s)
}

// Live prevents nested verification and raw reads from inheriting the
// display permission while preserving cancellation and deadlines.
func Live(ctx context.Context) context.Context {
	if _, ok := ctx.Value(permission{}).(scope); !ok {
		return ctx
	}
	return context.WithValue(ctx, permission{}, struct{}{})
}

type Fill struct {
	file    *os.File
	box     cipher.AEAD
	started time.Time
	expires int64
	request *http.Request
}

// Lookup runs after normal token resolution and proactive refresh. A miss
// may reserve a new inode. Only that descriptor can receive the response:
// a later miss or invalidation unlinks it even if the request is still in flight.
func Lookup(req *http.Request, modified string) ([]byte, *Fill) {
	s, ok := req.Context().Value(permission{}).(scope)
	if !ok || req.Context().Err() != nil || !allowsReuse(req.Header, time.Now(), lifetime) {
		return nil, nil
	}
	token := authutil.NormalizeToken(req.Header.Get("Authorization"))
	if token == "" {
		return nil, nil
	}
	now := time.Now()
	if exp, known := authutil.TokenExpFromToken(token); known {
		if exp <= now.Unix() {
			return nil, nil
		}
		s.expires = exp
	}
	if expired(s.expires, now) {
		return nil, nil
	}
	// The dashboard requests a full list with revision zero. Never substitute
	// a response to the CLI listing's timestamp-based request or vice versa.
	name := listing
	if modified == "0" {
		name = dashboard
	}
	box, err := newBox(token, s, req, name)
	if err != nil {
		return nil, nil
	}
	data, file := lookupFile(name, func(data []byte) []byte {
		return openSnapshot(box, data, time.Now(), s.expires)
	})
	if file == nil {
		return data, nil
	}
	return nil, &Fill{file: file, box: box, started: time.Now(), expires: s.expires, request: req.Clone(req.Context())}
}

// Bind both the credential and every response-affecting header. No token,
// token digest, account identifier or signed media URL is written in clear.
func newBox(token string, s scope, req *http.Request, name string) (cipher.AEAD, error) {
	h := sha256.New()
	fmt.Fprintf(h, "pocketcastsctl/up-next/v1/%q/%q/%q/%q/%q/%d/%q", name, s.profile, s.source, s.session, s.account, s.expires, req.URL.String())
	for _, key := range slices.Sorted(maps.Keys(req.Header)) {
		fmt.Fprintf(h, "/%q=%q", key, req.Header[key])
	}
	key, err := hkdf.Key(sha256.New, []byte(token), nil, string(h.Sum(nil)), 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func expired(exp int64, now time.Time) bool { return exp != 0 && exp <= now.Unix() }

func openSnapshot(box cipher.AEAD, data []byte, now time.Time, exp int64) []byte {
	plain, err := box.Open(nil, nil, data, nil)
	if err != nil || len(plain) <= 8 || expired(exp, now) {
		return nil
	}
	age := now.Sub(time.Unix(0, int64(binary.BigEndian.Uint64(plain))))
	if age < 0 || age >= lifetime {
		return nil
	}
	return plain[8:]
}

func (f *Fill) Close() { _ = f.file.Close() }

// Save accepts only a complete, direct response to the original request.
// A redirect or a 401 replay can have a different credential or issuer.
func (f *Fill) Save(resp *http.Response, body []byte) {
	// net/http may shallow-copy requests to attach a timeout.
	req := resp.Request
	if req == nil || req.URL == nil || req.Response != nil ||
		req.URL.String() != f.request.URL.String() || req.Method != f.request.Method ||
		!maps.EqualFunc(req.Header, f.request.Header, slices.Equal[[]string]) {
		return
	}
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Range")) != 0 ||
		len(resp.Trailer) != 0 || !allowsReuse(resp.Header, f.started, lifetime) || len(body) == 0 || len(body) > maxBody ||
		(resp.ContentLength >= 0 && int64(len(body)) != resp.ContentLength) ||
		f.request.Context().Err() != nil || time.Since(f.started) >= lifetime || expired(f.expires, time.Now()) {
		return
	}
	plain := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint64(plain, uint64(f.started.UnixNano()))
	sealed := f.box.Seal(nil, nil, append(plain, body...), nil)
	// A short write fails authentication and is treated as a miss.
	if currentReservation(f.file) {
		_, _ = f.file.Write(sealed)
	}
}

func allowsReuse(h http.Header, started time.Time, window time.Duration) bool {
	for _, key := range []string{"Pragma", "Expires", "Age", "Set-Cookie"} {
		if len(h.Values(key)) != 0 {
			return false
		}
	}
	for _, line := range h.Values("Vary") {
		for _, key := range strings.Split(line, ",") {
			if strings.TrimSpace(key) == "*" {
				return false
			}
		}
	}
	seenAge := false
	for _, line := range h.Values("Cache-Control") {
		for _, directive := range strings.Split(line, ",") {
			key, value, _ := strings.Cut(strings.ToLower(strings.TrimSpace(directive)), "=")
			switch strings.TrimSpace(key) {
			case "private", "public", "must-revalidate", "no-transform":
			case "max-age":
				if seenAge || !coversLifetime(value, h.Values("Date"), started, window) {
					return false
				}
				seenAge = true
			default:
				return false
			}
		}
	}
	return true
}

// Reuse only if the entire local window fits the server's freshness
// window. An upstream response can already be old when it arrives.
func coversLifetime(value string, dates []string, started time.Time, window time.Duration) bool {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
	}
	seconds, err := strconv.ParseUint(value, 10, 32)
	if err != nil || seconds < uint64(window/time.Second) {
		return false
	}
	if len(dates) == 0 {
		return true
	}
	date, err := http.ParseTime(dates[0])
	return len(dates) == 1 && err == nil && !date.Add(time.Duration(seconds)*time.Second).Before(started.Add(window))
}

func readBounded(file *os.File) []byte {
	const limit = maxBody + 64
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	return data
}
