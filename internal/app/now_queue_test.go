package app

import (
	"context"
	"net/http"
	"testing"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func collectNowAPIStatus(ctx context.Context, cfg config.Config, opts NowOptions, managerOpts authn.ManagerOptions) (NowAuthStatus, NowQueueStatus) {
	return probeNowAPI(ctx, cfg, opts, managerOpts).nowStatus(opts)
}

func TestCollectQueueStatusMissingAuthHeader(t *testing.T) {
	_, st := collectNowAPIStatus(context.Background(), missingCredentialConfig(t), NowOptions{}, authn.ManagerOptions{})
	if st.Status != "unauthorized" {
		t.Fatalf("status = %q, want unauthorized", st.Status)
	}
}

func TestCollectQueueStatusResponse(t *testing.T) {
	const ready = `{
  "up_next": {
    "episodes": [
      {"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","title":"Ep 1","published":"2025-12-17T09:15:00Z"},
      {"uuid":"826f30b0-adce-4f3b-b200-eacb1aa711eb","title":"Ep 2"}
    ]
  },
  "episodeSync":[
    {"uuid":"94c87775-4f63-42db-9684-e3b1b5fbac08","playedUpTo":1805}
  ]
}`
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   NowQueueStatus
	}{
		{"unauthorized", http.StatusUnauthorized, "unauthorized", NowQueueStatus{Status: "unauthorized", Error: "API returned 401 Unauthorized"}},
		{"parse failure", http.StatusOK, `{"unexpected":"shape"}`, NowQueueStatus{Status: "unavailable", Error: "failed to parse queue"}},
		{"ready", http.StatusOK, ready, NowQueueStatus{Status: "ready", Total: 2, NextTitle: "Ep 1", InProgressCount: 1}},
		{"empty", http.StatusOK, `{"episodes":[]}`, NowQueueStatus{Status: "empty"}},
		{"nested empty", http.StatusOK, `{"up_next":{"episodes":[]}}`, NowQueueStatus{Status: "empty"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := upNextResponseConfig(t, tc.status, tc.body)
			_, got := collectNowAPIStatus(context.Background(), cfg, NowOptions{}, authn.ManagerOptions{})
			if got != tc.want {
				t.Fatalf("queue = %+v, want %+v", got, tc.want)
			}
		})
	}
}
