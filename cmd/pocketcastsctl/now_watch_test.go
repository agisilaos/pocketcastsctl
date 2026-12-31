package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/retryafter"
)

func TestWatchNowCadence(t *testing.T) {
	const ms = time.Millisecond
	busy := errors.New("busy")
	for _, tc := range []struct {
		name      string
		status    app.QueueState
		err       error
		work, gap time.Duration
	}{
		{"fast", "ready", nil, 100 * ms, 250 * ms},
		{"near miss", "ready", nil, 229 * ms, 374 * ms},
		{"render reaches boundary", "empty", nil, 230 * ms, 500 * ms},
		{"skip multiple slots", "ready", nil, 510 * ms, 750 * ms},
		{"parse failure", "unavailable", nil, 100 * ms, 370 * ms},
		{"unauthorized", "unauthorized", busy, 100 * ms, 370 * ms},
		{"server backoff", "unavailable", retryafter.Wrap(busy, http.Header{"Retry-After": {"2"}}), 100 * ms, 2120 * ms},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				rendered := 0
				err := watchNow(context.Background(), 250*ms, 3, func(ctx context.Context) (app.NowSnapshot, error) {
					if got := time.Since(start); got != time.Duration(rendered)*tc.gap {
						t.Fatalf("update %d at %v", rendered, got)
					}
					if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != 12*time.Second {
						t.Fatal("missing snapshot timeout")
					}
					time.Sleep(tc.work)
					return app.NowSnapshot{Queue: app.NowQueueStatus{Status: tc.status}}, tc.err
				}, func(app.NowSnapshot) error {
					time.Sleep(20 * ms)
					rendered++
					return nil
				})
				if err != nil || rendered != 3 || time.Since(start) != 2*tc.gap+tc.work+20*ms {
					t.Fatalf("renders=%d elapsed=%v err=%v", rendered, time.Since(start), err)
				}
			})
		})
	}
}

func TestWatchNowRejectsUnsafeRetryAfterBeforeNextProbe(t *testing.T) {
	for _, values := range [][]string{{"21"}, {"1", "2"}} {
		synctest.Test(t, func(t *testing.T) {
			failure := retryafter.Wrap(errors.New("busy"), http.Header{"Retry-After": values})
			calls := 0
			err := watchNow(context.Background(), time.Second, 2, func(context.Context) (app.NowSnapshot, error) {
				calls++
				return app.NowSnapshot{}, failure
			}, func(app.NowSnapshot) error { return nil })
			if err == nil || calls != 1 {
				t.Fatalf("Retry-After %v: calls=%d err=%v", values, calls, err)
			}
		})
	}
}

func TestWatchNowCancellation(t *testing.T) {
	for _, at := range []time.Duration{0, 50 * time.Millisecond, 200 * time.Millisecond} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if at == 0 {
				cancel()
			} else {
				time.AfterFunc(at, cancel)
			}
			start := time.Now()
			calls, renders := 0, 0
			err := watchNow(ctx, time.Hour, 0, func(ctx context.Context) (app.NowSnapshot, error) {
				calls++
				select {
				case <-ctx.Done():
				case <-time.After(100 * time.Millisecond):
				}
				return app.NowSnapshot{}, ctx.Err()
			}, func(app.NowSnapshot) error {
				renders++
				return nil
			})
			if !errors.Is(err, context.Canceled) || time.Since(start) != at || (calls == 1) != (at > 0) || (renders == 1) != (at > 100*time.Millisecond) {
				t.Fatalf("cancel at %v: calls=%d renders=%d elapsed=%v err=%v", at, calls, renders, time.Since(start), err)
			}
		})
	}
}

func TestNowWatchLiveUpdatesAndInvalidBackoff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv(config.EnvConfigPath, filepath.Join(home, "config.json"))
	t.Setenv(config.EnvAccessToken, "fixture")
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "1")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n >= 3 {
			w.Header().Set("Retry-After", "invalid")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprintf(w, `{"episodes":[{"uuid":"11111111-1111-4111-8111-111111111111","title":"Live%d"}]}`, n)
	}))
	defer srv.Close()
	t.Setenv(config.EnvAPIBaseURL, srv.URL)
	code, out, stderr := boundedWatch(t, 4)
	if code != 1 || calls.Load() != 3 || !strings.Contains(out, "Live1") || !strings.Contains(out, "Live2") || !strings.Contains(stderr, "Retry-After") {
		t.Fatalf("code=%d requests=%d output=%q error=%q", code, calls.Load(), out, stderr)
	}
}

func TestWatchPacesFromLastRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		calls := 0
		err := watchNow(context.Background(), 250*time.Millisecond, 2, func(ctx context.Context) (app.NowSnapshot, error) {
			calls++
			trace := httptrace.ContextClientTrace(ctx)
			if trace == nil || trace.WroteHeaders == nil {
				t.Fatal("missing HTTP pacing hook")
			}
			trace.WroteHeaders()
			if calls == 1 {
				time.Sleep(248 * time.Millisecond)
				trace.WroteHeaders() // successful verification retry
				time.Sleep(time.Millisecond)
			}
			return app.NowSnapshot{Queue: app.NowQueueStatus{Status: "ready"}}, nil
		}, func(app.NowSnapshot) error { return nil })
		if err != nil || calls != 2 || time.Since(start) != 498*time.Millisecond {
			t.Fatalf("calls=%d gap=%v err=%v", calls, time.Since(start), err)
		}
	})
}

func TestWatchNowStopsImmediatelyOnRenderFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		calls := 0
		failure := errors.New("display unavailable")
		err := watchNow(context.Background(), time.Hour, 2, func(context.Context) (app.NowSnapshot, error) {
			calls++
			return app.NowSnapshot{}, nil
		}, func(app.NowSnapshot) error { return failure })
		if !errors.Is(err, failure) || calls != 1 || time.Since(start) != 0 {
			t.Fatalf("calls=%d elapsed=%v err=%v", calls, time.Since(start), err)
		}
	})
}

func TestWatchCancellationDuringFinalRender(t *testing.T) {
	for _, renderErr := range []error{nil, errors.New("display unavailable")} {
		ctx, cancel := context.WithCancel(context.Background())
		err := watchNow(ctx, time.Second, 1, func(context.Context) (app.NowSnapshot, error) {
			return app.NowSnapshot{}, nil
		}, func(app.NowSnapshot) error {
			cancel()
			return renderErr
		})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("lost interrupt with render error %v: %v", renderErr, err)
		}
	}
}

func TestNowWatchStopsUsingLegacyCredentialAfterLogout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv(config.EnvAccessToken, "")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("unexpected authorization on queue request")
		}
		if calls.Add(1) == 1 {
			// Complete logout before releasing the first response so the next
			// watch update must see the logged-out profile, regardless of timing.
			if _, err := authn.Logout(r.Context(), config.Default(), nil); err != nil {
				t.Errorf("logout: %v", err)
			}
		}
		fmt.Fprint(w, `{"episodes":[]}`)
	}))
	defer srv.Close()
	t.Setenv(config.EnvAPIBaseURL, srv.URL)
	writeSmokeConfig(t, srv.URL)

	code, out, stderr := boundedWatch(t, 2)
	if n := calls.Load(); n != 1 {
		t.Fatalf("got %d authenticated requests, want only the one before logout", n)
	}
	if code != 0 || !strings.Contains(out, "CLI: CONFIGURED | source legacy_config") || !strings.Contains(out, "Up Next: sign in to the CLI") {
		t.Fatalf("code=%d output=%q error=%q", code, out, stderr)
	}
}

func TestNowWatchStopsBeforeProbingWithUnsafeConfig(t *testing.T) {
	for _, tc := range []struct{ name, profile, want string }{
		{"invalid profile", "{", "cannot reload watch configuration"},
		{"changed endpoint", `{"api_base_url":"http://127.0.0.1:1"}`, "API base URL changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("PATH", home)
			t.Setenv(config.EnvAccessToken, "fixture")
			t.Setenv(config.EnvAPIBaseURL, "")
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				if err := os.WriteFile(config.Path(), []byte(tc.profile), 0o600); err != nil {
					t.Errorf("replace profile: %v", err)
				}
				fmt.Fprint(w, `{"episodes":[]}`)
			}))
			defer srv.Close()
			writeSmokeConfig(t, srv.URL)
			code, out, stderr := boundedWatch(t, 2)
			if code != 1 || calls.Load() != 1 || strings.Count(out, "Now playing · Updated") != 1 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("code=%d requests=%d output=%q error=%q", code, calls.Load(), out, stderr)
			}
		})
	}
}

func TestNowWatchRejectsNegativeLimitBeforeFetching(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	calls := cli.continueQueueFixture(t, func(w http.ResponseWriter, _ int) {
		// Terminate even a broken unlimited watch on the first request.
		w.Header().Set("Retry-After", "invalid")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	code, out, stderr := cli.runForTest(t, strings.Fields("now --watch --max-updates=-1"), "")
	if code != 2 || calls.Load() != 0 || out != "" || !strings.Contains(stderr, "max-updates") {
		t.Fatalf("exit %d, requests %d, output %q, error %q", code, calls.Load(), out, stderr)
	}
}

func boundedWatch(t *testing.T, limit int) (int, string, string) {
	cli := newInvocation("pc")
	return cli.runForTestWithRunner(t, []string{"--watch"}, "", func(cli invocation, args []string) int {
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return cli.nowWithSchedule(args, cfg, config.Load, time.Millisecond, limit)
	})
}
