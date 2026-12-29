// Package retryafter carries server backoff through wrapped HTTP errors.
package retryafter

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type hint struct {
	error
	delay time.Duration
	valid bool
}

func (h *hint) Unwrap() error { return h.error }

// Wrap retains neither the response nor untrusted header text. No header
// leaves the error unchanged. An invalid hint blocks retries, even when
// the ordinary backoff would permit one.
func Wrap(err error, header http.Header) error {
	values := header.Values("Retry-After")
	if len(values) == 0 {
		return err
	}
	h := &hint{error: err}
	if len(values) != 1 {
		return h
	}
	value := strings.Trim(values[0], " \t")
	if value == "" {
		return h
	}
	// An HTTP-date starts with a weekday. Numeric overflow must never
	// turn into an alternative interpretation of the server delay.
	if value[0] >= '0' && value[0] <= '9' {
		if n, e := strconv.ParseUint(value, 10, 31); e == nil {
			h.delay = time.Duration(n) * time.Second
			h.valid = true
		}
		return h
	}
	if date, e := http.ParseTime(value); e == nil {
		// An ahead-of-server local clock must not shorten a rate limit.
		// Never let an untrusted Date shorten the local wait either.
		h.delay = max(0, time.Until(date))
		h.valid = true
		if raw := header.Get("Date"); raw != "" {
			if server, err := http.ParseTime(raw); err == nil {
				h.delay = max(h.delay, date.Sub(server))
			}
		}
	}
	return h
}

// Present reports whether the response carried Retry-After, even if malformed.
func Present(err error) bool {
	_, ok := errors.AsType[*hint](err)
	return ok
}

// Preserve carries the server delay across a change of error cause, e.g.
// when a deadline expires while reading the response body.
func Preserve(original, cause error) error {
	if h, ok := errors.AsType[*hint](original); ok {
		return &hint{error: cause, delay: h.delay, valid: h.valid}
	}
	return cause
}

// Delay never shortens either backoff. Don't hold a CLI command open
// beyond its deadline (or indefinitely with a background context).
func Delay(err error, backoff time.Duration, deadline time.Time) (time.Duration, bool) {
	h, ok := errors.AsType[*hint](err)
	if !ok {
		return backoff, true
	}
	delay := max(backoff, h.delay)
	if !h.valid || (deadline.IsZero() && delay > 20*time.Second) || (!deadline.IsZero() && delay >= time.Until(deadline)) {
		return 0, false
	}
	return delay, true
}
