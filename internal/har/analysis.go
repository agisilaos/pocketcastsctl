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
		if post := req.PostData; post != nil && (strings.Contains(post.MimeType, "json") || strings.Contains(strings.ToLower(post.MimeType), "json")) {
			body = scanner.inspectBody(post.Text)
			body.json = true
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

func requestHints(req *Request, body operation) hintSet {
	var hints hintSet
	if len(req.Cookies) > 0 {
		hints |= cookieHint
	}
	for _, h := range req.Headers {
		name := strings.TrimSpace(h.Name)
		hint := headerHint(name)
		if hint == 0 {
			hint = headerHint(strings.ToLower(name))
		}
		hints |= hint
		if hints == authHint|csrfHint|cookieHint {
			break
		}
	}
	if body.json {
		hints |= jsonHint
	}
	if body.kind != notGraphQL {
		hints |= graphqlHint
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
