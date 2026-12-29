package har

import (
	"math/bits"
	"net/url"
	"strings"
)

// Status, Method and PathPrefix select requests. MinCount and Top apply only
// to counted groups, leaving the matched request total unchanged.
type ReportOptions struct {
	Host, Method, PathPrefix string
	Status                   StatusFilter
	MinCount, Top            int
}

func (opts ReportOptions) countedOnly() bool { return opts.MinCount > 0 || opts.Top > 0 }

func (opts ReportOptions) rank(a, b int) int {
	if opts.Top > 0 {
		return b - a
	}
	return 0
}

func (opts ReportOptions) size(n int) int {
	if opts.Top > 0 {
		return min(n, opts.Top)
	}
	return n
}

type destination struct {
	host, path, scheme string
	port, query        bool
}

func scanEntries(f File, opts ReportOptions, visit func(*Entry, destination)) int {
	return scanFiltered(f.Log.Entries, opts, func(e *Entry) (int, string, string) {
		return e.Response.Status, e.Request.Method, e.Request.URL
	}, visit)
}

// Cache one accepted and one rejected URL for interleaved API calls.
// Each report can decode just the fields it needs.
func scanFiltered[T any](entries []T, opts ReportOptions, fields func(*T) (int, string, string), visit func(*T, destination)) int {
	filter := strings.ToLower(strings.TrimSpace(opts.Host))
	method := strings.TrimSpace(opts.Method)
	suffix := "." + filter
	var last, rejected string
	var target destination
	matched := 0
	for i := range entries {
		entry := &entries[i]
		status, verb, address := fields(entry)
		if !opts.Status.matches(status) {
			continue
		}
		if method != "" && !strings.EqualFold(strings.TrimSpace(verb), method) {
			continue
		}
		raw := strings.TrimSpace(address)
		if raw == "" || raw == rejected {
			continue
		}
		if raw != last {
			u, err := url.Parse(raw)
			if err != nil {
				rejected = raw
				continue
			}
			host := strings.ToLower(u.Hostname())
			if host == "" || (filter != "" && host != filter && !strings.HasSuffix(host, suffix)) {
				rejected = raw
				continue
			}
			path := u.EscapedPath()
			if !strings.HasPrefix(path, opts.PathPrefix) {
				rejected = raw
				continue
			}
			last = raw
			target = destination{host: host, path: path, scheme: u.Scheme, port: u.Port() != "", query: u.RawQuery != ""}
		}
		matched++
		visit(entry, target)
	}
	return matched
}

// Body strings borrow the input and must be copied if retained.
func scanRequests(f File, opts ReportOptions, scanner bodyScanner, visit func(*Request, destination, operation)) int {
	var lastMIME, lastText string
	var isJSON bool
	var previous operation
	return scanEntries(f, opts, func(entry *Entry, target destination) {
		req := &entry.Request
		var body operation
		if post := req.PostData; post != nil {
			if post.MimeType != lastMIME {
				lastMIME = post.MimeType
				isJSON = strings.Contains(lastMIME, "json") || strings.Contains(strings.ToLower(lastMIME), "json")
			}
			if isJSON {
				// Only the latest result owns the scanner's reusable variable set.
				if post.Text != lastText {
					lastText = post.Text
					previous = scanner.inspectBody(lastText)
				}
				body = previous
				body.json = true
			}
		}
		visit(req, target, body)
	})
}

type hintSet uint8

const (
	authHint hintSet = 1 << iota
	cookieHint
	csrfHint
	graphqlHint
	jsonHint
	headerHints = authHint | cookieHint | csrfHint
)

// Recognize common spellings directly so typical captures need no case conversion.
func headerHint(name string) hintSet {
	switch name {
	case "Authorization", "authorization":
		return authHint
	case "Cookie", "cookie":
		return cookieHint
	case "X-CSRF-Token", "X-XSRF-Token", "x-csrf-token", "x-xsrf-token":
		return csrfHint
	}
	return 0
}

func (hints hintSet) include(req *Request, body operation) hintSet {
	if len(req.Cookies) > 0 {
		hints |= cookieHint
	}
	if body.json {
		hints |= jsonHint
	}
	if body.kind != notGraphQL {
		hints |= graphqlHint
	}
	for i := range req.Headers {
		if hints&headerHints == headerHints {
			break
		}
		name := strings.TrimSpace(req.Headers[i].Name)
		// All recognized names begin with A, C or X. Keep the Unicode
		// fallback for non-ASCII header names.
		if len(name) == 0 {
			continue
		}
		switch name[0] {
		case 'A', 'a', 'C', 'c', 'X', 'x':
		default:
			if name[0] < 128 {
				continue
			}
		}
		hint := headerHint(name)
		if hint == 0 {
			hint = headerHint(strings.ToLower(name))
		}
		hints |= hint
	}
	return hints
}

func (h hintSet) names() []string {
	if h == 0 {
		return nil
	}
	names := make([]string, 0, bits.OnesCount8(uint8(h)))
	for _, hint := range [...]struct {
		flag hintSet
		name string
	}{
		{authHint, "authz"}, {cookieHint, "cookie"}, {csrfHint, "csrf"}, {graphqlHint, "graphql"}, {jsonHint, "json"},
	} {
		if h&hint.flag != 0 {
			names = append(names, hint.name)
		}
	}
	return names
}
