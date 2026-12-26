package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/config"
)

func TestNowDisplaysTokenExpiryAtMinuteBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			seconds int64
			want    string
		}{
			{0, "expired"},
			{1, "in <1m"},
			{21, "in <1m"},
			{59, "in <1m"},
			{60, "in 1m"},
		} {
			auth := app.NowAuthStatus{Status: "configured", TokenExpiryKnown: true, TokenExpiryUnix: time.Now().Unix() + tc.seconds}
			cli := newInvocation("pocketcastsctl")
			_, stdout, _ := cli.runForTestWithRunner(t, nil, "", func(cli invocation, _ []string) int {
				cli.printNowHuman(app.NowSnapshot{Auth: auth}, config.Config{})
				return 0
			})
			if !strings.Contains(stdout, "expiry "+tc.want+"\n") {
				t.Errorf("with %d seconds remaining, expected %q in %q", tc.seconds, tc.want, stdout)
			}
		}
	})
}
