package main

import (
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
)

func TestInvocationKeepsItsOwnOutput(t *testing.T) {
	cli := newInvocation("pc")
	if cli.stdin != os.Stdin || cli.stdout != os.Stdout || cli.stderr != os.Stderr {
		t.Fatal("invocation did not bind the system streams")
	}
	for _, name := range []string{"alpha", "beta"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			child := cli
			var out, diagnostics strings.Builder
			child.stdin, child.stdout, child.stderr = strings.NewReader("1\n"), &out, &diagnostics
			child.versionText = name
			code := child.runNowInteractive([][]string{{"version"}})
			if code != 0 || out.String() != name+"\n" || !strings.Contains(diagnostics.String(), "running") {
				t.Fatalf("nested command escaped its streams: %d %q %q", code, out.String(), diagnostics.String())
			}
			if code := child.run([]string{"help", name}); code != 2 || !strings.Contains(diagnostics.String(), "unknown help topic: "+name) || !strings.Contains(out.String(), "Start here") {
				t.Errorf("help routed to the wrong output: exit %d", code)
			}
		})
	}
}

func TestNullDeviceCannotAuthorizePrompt(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cli := newInvocation("pc")
	cli.stdin, cli.stdout = f, f
	if cli.stdinIsTTY() || cli.stdoutIsTTY() {
		t.Fatal("the null device cannot answer a prompt or display terminal control sequences")
	}
}

func TestDashboardUsesInvocationToolLookup(t *testing.T) {
	cli := newInvocation("pc")
	cli.setupEnvironmentForTest(t, false, false)
	t.Setenv(config.EnvAccessToken, "")
	cli.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	cli.webControllerFactory = func(browsercontrol.Options) (*browsercontrol.Controller, error) {
		t.Error("dashboard bypassed the command's tool lookup")
		return nil, os.ErrNotExist
	}
	code, out, stderr := cli.runForTest(t, []string{"now", "--json"}, "")
	if code != 0 || stderr != "" || !strings.Contains(out, "osascript not found") {
		t.Fatalf("dashboard missed the unavailable tool: %d %q %q", code, out, stderr)
	}
}
