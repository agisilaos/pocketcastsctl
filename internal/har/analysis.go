package har

import (
	"math/bits"
	"net/url"
	"strings"
)

type destination struct{ host, path string }

// scanRequests shares URL filtering and body classification across reports.
// Cache one accepted and one rejected URL for interleaved API calls.
// Body strings borrow the input and must be copied if retained.
func scanRequests(f File, filter string, scanner bodyScanner, visit func(*Request, destination, operation)) int {
	filter = strings.ToLower(filter)
	suffix := "." + filter
	var last, rejected string
	var target destination
	var lastMIME, lastText string
	var isJSON bool
	var previous operation
	matched := 0
	for i := range f.Log.Entries {
		req := &f.Log.Entries[i].Request
		raw := strings.TrimSpace(req.URL)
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
			last = raw
			target = destination{host, u.EscapedPath()}
		}
		matched++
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
	}
	return matched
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
