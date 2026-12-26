package authn

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
)

func TestAPIValidateIgnoresTransportStatusText(t *testing.T) {
	failure := errors.New("HTTP 401 Unauthorized")
	calls := 0
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			calls++
			return nil, failure
		},
	}}
	_, err := NewAPI("https://example.invalid", client).Validate(context.Background(), Session{
		AccessToken: "fixture", RefreshToken: "fixture-refresh",
	})
	if !errors.Is(err, failure) || calls != 1 {
		t.Fatalf("error=%v requests=%d, want the transport failure without a refresh", err, calls)
	}
}
