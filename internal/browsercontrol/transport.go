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

const controlMiss = `{"clicked":false,"clickedLabel":""}`

// The document may still be the old one even after the tab URL changes.
// Check and click in the same JavaScript task.
func guardClick(js, url string) string {
	literal, _ := json.Marshal(url)
	return `location.href === ` + string(literal) + ` ? (` + js + `) : '` + controlMiss + `'`
}

// Platform adapters may decline before dispatch. Never replay a command
// through another transport after a click or navigation may have occurred.
var nativeChrome func(context.Context, browserRequest) (string, error, bool)

func (c *Controller) request(ctx context.Context, r browserRequest) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.needle = c.urlContains
	if c.browser.kind == kindChromium && c.browser.appName == "Google Chrome" && nativeChrome != nil {
		// Preserve custom script runners selected by the caller's PATH.
		if runner, err := exec.LookPath("osascript"); err == nil && runner == "/usr/bin/osascript" {
			if result, err, handled := nativeChrome(ctx, r); handled {
				return result, err
			}
		}
	}
	if r.destination != nil && r.destination.tabID != 0 {
		return "", errors.New("could not locate the navigated Chrome tab")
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

func runAppleScript(ctx context.Context, script string, args ...string) (string, error) {
	commandArgs := make([]string, 0, len(args)+2)
	commandArgs = append(commandArgs, "-e", script)
	commandArgs = append(commandArgs, args...)
	output, err := exec.CommandContext(ctx, "osascript", commandArgs...).CombinedOutput()
	result := strings.TrimSpace(string(output))
	if err != nil {
		if result == "" {
			result = err.Error()
		}
		return "", errors.New(result)
	}
	return result, nil
}
