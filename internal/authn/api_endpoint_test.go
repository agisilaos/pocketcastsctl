package authn

import (
	"net/http"
	"slices"
	"testing"

	"pocketcastsctl/internal/pocketcasts"
)

type endpointRecorder struct{ urls []string }

func (r *endpointRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.urls = append(r.urls, req.URL.String())
	req.Body.Close()
	return &http.Response{StatusCode: http.StatusBadRequest, Body: http.NoBody}, nil
}

func TestLoginAndQueueAPIEndpoints(t *testing.T) {
	for _, tt := range []struct{ name, base, want string }{
		{"omitted", "", "https://api.pocketcasts.com"},
		{"custom prefix", " https://custom.example/TenantA/// ", "https://custom.example/TenantA"},
		{"spaces", "  ", ""},
		{"slashes", "///", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorder := &endpointRecorder{}
			client := &http.Client{Transport: recorder}
			_, loginErr := NewAPI(tt.base, client).Login(t.Context(), "test@example.com", "fixture")
			_, queueErr := pocketcasts.New(pocketcasts.Options{BaseURL: tt.base, HTTP: client}).UpNextList(t.Context(), "0")
			if loginErr == nil || queueErr == nil {
				t.Fatal("expected invalid base or recorded HTTP error")
			}
			var want []string
			if tt.want != "" {
				want = []string{tt.want + "/user/login_pocket_casts", tt.want + "/up_next/list"}
			}
			if !slices.Equal(recorder.urls, want) {
				t.Fatalf("requested %v, want %v", recorder.urls, want)
			}
		})
	}
}
