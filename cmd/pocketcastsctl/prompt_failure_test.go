//go:build darwin || linux

package main

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
)

func TestIncompleteDashboardPrompt(t *testing.T) {
	for _, limit := range []int{1, len("Run suggested action number (or press Enter to skip): ") + 1} {
		cli := newInvocation("pc")
		in := strings.NewReader("1\n")
		var output strings.Builder
		cli.stdin, cli.stderr, cli.stdout = in, &shortWriter{limit: limit}, &output
		code := cli.runNowInteractive([][]string{{"version"}})
		if code != 1 || output.Len() != 0 || (limit == 1 && in.Len() == 0) {
			t.Errorf("limit %d, exit %d, remaining %d, output %q", limit, code, in.Len(), output.String())
		}
	}
}

func TestIncompleteSignInPrompts(t *testing.T) {
	for _, tc := range []struct {
		input string
		limit int
	}{{"1\n", 1}, {"bad\n1\n", len("Method: ") + 1}} {
		host := commandHost{stderr: &shortWriter{limit: tc.limit}}
		if _, ok := host.promptSignIn(bufio.NewReader(strings.NewReader(tc.input)), "Method: ", "Retry", func(s string) bool { return s == "1" }); ok {
			t.Errorf("accepted input after short write at %d", tc.limit)
		}
	}
	cli := newInvocation("pc")
	cli.setupSignedOutForTest(t)
	in := strings.NewReader("2\ninvalid\n")
	cli.stdin, cli.stderr = in, &shortWriter{limit: len("setup step 2/4: ensure auth is configured\n") + 1}
	cli.setupStepAuth(config.Default(), setupOptions{})
	if in.Len() == 0 {
		t.Error("read a choice after losing the sign-in menu")
	}
}

func TestIncompleteTerminalPrompts(t *testing.T) {
	for _, name := range []string{"password", "replacement", "profile menu", "profile retry"} {
		t.Run(name, func(t *testing.T) {
			master, slave, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer slave.Close()
			defer master.Close()
			timeout := time.AfterFunc(4*time.Second, func() { master.Close() })
			defer timeout.Stop()
			input := "yes\n"
			if strings.HasPrefix(name, "profile") {
				input = "1\n"
			}
			out := &shortWriter{limit: 1}
			if name == "profile retry" {
				input = "9\n1\n"
				out.limit = len("Multiple signed-in Pocket Casts profiles found:\n  1. One\n  2. Two\nChoose a profile: ") + 1
			}
			if _, err := master.WriteString(input); err != nil {
				t.Fatal(err)
			}
			host := commandHost{stdin: slave, stderr: out}
			switch name {
			case "password":
				_, err = host.promptSecret("Password: ")
			case "replacement":
				_, err = host.confirmSessionReplacement(authn.ResolvedSession{Source: "stored", AccountID: "old"}, authn.Session{AccountID: "new"}, false, true)
			default:
				_, err = host.selectBrowserCandidate([]authn.BrowserCandidate{{Profile: "One"}, {Profile: "Two"}}, true, bufio.NewReader(slave))
			}
			if !errors.Is(err, io.ErrShortWrite) {
				t.Errorf("accepted input or lost write error: %v", err)
			}
		})
	}
}
