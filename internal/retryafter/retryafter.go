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
}

func (h *hint) Unwrap() error { return h.error }

// Wrap retains neither the response nor untrusted header text. A negative
// delay marks an ambiguous or excessive hint: do not schedule another request.
func Wrap(err error, header http.Header) error {
	values := header.Values("Retry-After")
	if len(values) == 0 {
		return err
	}
	h := &hint{err, -1}
	if len(values) != 1 {
		return h
	}
	value := strings.Trim(values[0], " \t")
	if n, e := strconv.ParseUint(value, 10, 31); e == nil {
		h.delay = time.Duration(n) * time.Second
	} else if date, e := http.ParseTime(value); e == nil {
		// An ahead-of-server local clock must not shorten a rate limit.
		// Never let an untrusted Date shorten the local wait either.
		h.delay = max(0, time.Until(date))
		if server, err := http.ParseTime(header.Get("Date")); err == nil {
			h.delay = max(h.delay, date.Sub(server))
		}
	}
	return h
}

// Preserve carries the server delay across a change of error cause, e.g.
// when a deadline expires while reading the response body.
func Preserve(original, cause error) error {
	var h *hint
	if errors.As(original, &h) {
		return &hint{cause, h.delay}
	}
	return cause
}

// Delay never shortens either backoff. Don't hold a CLI command open
// beyond its deadline (or indefinitely with a background context).
func Delay(err error, backoff time.Duration, deadline time.Time) (time.Duration, bool) {
	var h *hint
	if !errors.As(err, &h) {
		return backoff, true
	}
	delay := max(backoff, h.delay)
	if h.delay < 0 || (deadline.IsZero() && delay > 20*time.Second) || (!deadline.IsZero() && delay >= time.Until(deadline)) {
		return 0, false
	}
	return delay, true
}
