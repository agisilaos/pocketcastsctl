package browsercontrol

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
)

type operation uint8

const (
	evaluate operation = iota
	click
	navigate
	listTabs
)

type browserRequest struct {
	op              operation
	needle, payload string
	destination     *playDestination
}

// The transport determines the navigation acknowledgement format. Never
// infer the transport from an untrusted script's output.
type browserTransport uint8

const (
	appleScriptTransport browserTransport = iota + 1
	nativeChromeTransport
)

type browserReply struct {
	transport browserTransport
	value     string
}

const controlMiss = `{"clicked":false,"clickedLabel":""}`

// The document may still be the old one even after the tab URL changes.
// Check and click in the same JavaScript task.
func guardClick(js, url string) string {
	literal, _ := json.Marshal(url)
	return `location.href === ` + string(literal) + ` ? (` + js + `) : '` + controlMiss + `'`
}

// Platform adapters may decline before dispatch. Never replay a command
// through another transport after a click or navigation may have occurred.
func (c *Controller) request(ctx context.Context, r browserRequest) (browserReply, error) {
	if err := ctx.Err(); err != nil {
		return browserReply{}, err
	}
	r.needle = c.urlContains
	if c.browser.kind == kindChromium && c.browser.appName == "Google Chrome" {
		// Preserve custom script runners selected by the caller's PATH.
		if runner, err := exec.LookPath("osascript"); err == nil && runner == "/usr/bin/osascript" {
			if result, err, handled := runChrome(ctx, r); handled {
				return browserReply{transport: nativeChromeTransport, value: result}, err
			}
		}
	}
	if r.destination != nil && r.destination.chromeTabID != nil {
		return browserReply{}, errors.New("could not locate the navigated Chrome tab")
	}
	scripts := c.browser.scripts()
	switch r.op {
	case listTabs:
		return runAppleScript(ctx, scripts.listURLs, c.browser.appName)
	case navigate:
		return runAppleScript(ctx, scripts.setURL, c.browser.appName, r.needle, r.payload)
	case click:
		return runAppleScript(ctx, scripts.evaluate, c.browser.appName, r.needle, r.payload, "click")
	default:
		return runAppleScript(ctx, scripts.evaluate, c.browser.appName, r.needle, r.payload)
	}
}

func runAppleScript(ctx context.Context, script string, args ...string) (browserReply, error) {
	commandArgs := make([]string, 0, len(args)+2)
	commandArgs = append(commandArgs, "-e", script)
	commandArgs = append(commandArgs, args...)
	// Only stdout carries a protocol reply. A successful runner can also
	// print system warnings on stderr. On failure prefer its diagnostic.
	output, err := exec.CommandContext(ctx, "osascript", commandArgs...).Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			if diagnostic := strings.TrimSpace(string(exit.Stderr)); diagnostic != "" {
				return browserReply{}, errors.New(diagnostic)
			}
		}
		if result := strings.TrimSpace(string(output)); result != "" {
			return browserReply{}, errors.New(result)
		}
		return browserReply{}, err
	}
	return browserReply{transport: appleScriptTransport, value: strings.TrimSpace(string(output))}, nil
}
