//go:build !darwin

package browsercontrol

import "context"

// Native Apple events are only available on macOS.
func runChrome(context.Context, browserRequest) (string, error, bool) {
	return "", nil, false
}
