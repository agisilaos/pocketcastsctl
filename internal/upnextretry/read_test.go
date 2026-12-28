package upnextretry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/pocketcasts"
	"pocketcastsctl/internal/retryafter"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(code int, body string, hint ...string) *http.Response {
	h := make(http.Header)
	for _, v := range hint {
		h.Add("Retry-After", v)
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}

type truncated struct{}

func (truncated) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestReadSchedule(t *testing.T) {
	for _, tc := range []struct {
		name   string
		code   int
		hints  []string
		want   []int64
		status int
	}{
		{"success", 200, nil, []int64{0}, 0},
		{"disconnect", 0, nil, []int64{0, 25, 600}, 0},
		{"truncated rejection", 403, nil, []int64{0}, 403},
		{"permanent timeout text", 400, nil, []int64{0}, 400},
		{"unauthorized", 401, nil, []int64{0}, 401},
		{"server", 503, nil, []int64{0, 200, 600}, 0},
		{"rate limited", 429, []string{"1"}, []int64{0, 1000, 2000}, 0},
		{"zero cannot shorten", 503, []string{"0"}, []int64{0, 200, 600}, 0},
		{"over budget", 429, []string{"8"}, []int64{0}, 429},
		{"overflow", 503, []string{"9999999999999999999999"}, []int64{0}, 503},
		{"malformed", 503, []string{"-1"}, []int64{0}, 503},
		{"conflicting", 429, []string{"0", "1"}, []int64{0}, 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				start := time.Now()
				var times []int64
				var original string
				rt := transport(func(r *http.Request) (*http.Response, error) {
					data, err := io.ReadAll(r.Body)
					r.Body.Close()
					if err != nil || r.Method != "POST" || r.URL.Path != "/up_next/list" || !strings.Contains(string(data), `"serverModified":"77"`) || (original != "" && original != string(data)) {
						t.Fatalf("request changed: %s %v", data, err)
					}
					original = string(data)
					times = append(times, time.Since(start).Milliseconds())
					if len(times) == 3 || tc.code == 200 {
						return response(200, `{"episodes":[]}`), nil
					}
					if tc.code == 0 {
						return nil, io.EOF
					}
					res := response(tc.code, "timeout EOF", tc.hints...)
					if tc.code == 403 {
						res.Body = io.NopCloser(truncated{})
					}
					return res, nil
				})
				client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: rt}})
				snapshot, calls, err := fetch(ctx, client, "77", 3, 200*time.Millisecond)
				if !slices.Equal(times, tc.want) || calls != len(times) || Status(err) != tc.status || (tc.status == 0 && (err != nil || snapshot.ParseError != nil || len(snapshot.RawResponse()) == 0)) {
					t.Fatalf("attempts=%v calls=%d err=%v parse=%v", times, calls, err, snapshot.ParseError)
				}
			})
		})
	}
}

type brokenTokens struct{ proactive bool }

func (s brokenTokens) AccessToken(context.Context) (string, error) {
	if s.proactive {
		return "", io.EOF
	}
	return "expired", nil
}
func (brokenTokens) ForceRefresh(context.Context) (string, error) { return "", io.ErrUnexpectedEOF }

func TestNoRetryOfAmbiguousCredentialExchange(t *testing.T) {
	for _, proactive := range []bool{true, false} {
		rt := transport(func(*http.Request) (*http.Response, error) { return response(401, ""), nil })
		client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: rt}, TokenSource: brokenTokens{proactive}})
		_, calls, err := fetch(context.Background(), client, "0", 3, time.Millisecond)
		if calls != 1 || !(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
			t.Fatalf("proactive=%v calls=%d err=%v", proactive, calls, err)
		}
	}
}

func TestRetryAfterDateAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		rt := transport(func(*http.Request) (*http.Response, error) {
			return response(503, "", start.UTC().Add(2*time.Second).Format(http.TimeFormat)), nil
		})
		client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: rt}})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(500*time.Millisecond, cancel)
		_, calls, err := fetch(ctx, client, "0", 3, 200*time.Millisecond)
		if !errors.Is(err, context.Canceled) || calls != 1 || time.Since(start) != 500*time.Millisecond {
			t.Fatalf("calls=%d err=%v time=%v", calls, err, time.Since(start))
		}
	})
}

func TestNoRetryOfMisroutedList(t *testing.T) {
	for _, suffix := range []string{"?q=", "#"} {
		rt := transport(func(*http.Request) (*http.Response, error) {
			t.Fatal("misrouted POST reached transport")
			return nil, io.EOF
		})
		client := pocketcasts.New(pocketcasts.Options{BaseURL: "https://example.test/up_next/remove" + suffix, HTTP: &http.Client{Transport: rt}})
		_, calls, err := fetch(context.Background(), client, "0", 3, time.Millisecond)
		if err == nil || calls != 1 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	}
}

type stalledBody struct{ ctx context.Context }

func (b stalledBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }

func TestRetryAfterSurvivesFailedRead(t *testing.T) {
	for _, code := range []int{307, 429, 503} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			rt := transport(func(r *http.Request) (*http.Response, error) {
				res := response(code, "", "15")
				res.Body = io.NopCloser(stalledBody{r.Context()})
				return res, nil
			})
			client := pocketcasts.New(pocketcasts.Options{HTTP: &http.Client{Transport: rt}})
			_, calls, err := fetch(ctx, client, "0", 2, time.Millisecond)
			delay, ok := retryafter.Delay(err, 0, time.Time{})
			if calls != 1 || !ok || delay != 15*time.Second || (code != 307 && !errors.Is(err, context.DeadlineExceeded)) {
				t.Fatalf("status=%d calls=%d err=%v delay=%v ok=%t", code, calls, err, delay, ok)
			}
		})
	}
}

func TestUpNextRetryUsesStructuredErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"cancelled", context.Canceled, false},
		{"missing credential", fmt.Errorf("load: %w", authn.ErrNotConfigured), false},
		{"unavailable credential", authn.ErrCredentialUnavailable, false},
		{"EOF", fmt.Errorf("read: %w", io.EOF), true},
		{"unexpected EOF", io.ErrUnexpectedEOF, true},
		{"refused", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, true},
		{"broken pipe", syscall.EPIPE, true},
		{"request timeout", &url.Error{Op: "Post", Err: context.DeadlineExceeded}, true},
		{"temporary DNS", &net.DNSError{IsTemporary: true}, true},
		{"text", errors.New("timeout temporarily unavailable EOF connection refused"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := Retryable(test.err); got != test.want {
				t.Fatalf("retryable(%v)=%v, want %v", test.err, got, test.want)
			}
		})
	}
}
