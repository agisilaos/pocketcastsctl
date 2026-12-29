package har

import (
	"math/bits"
	"net/url"
	"strings"
)

type destination struct{ host, path string }

// scanRequests shares URL filtering and body classification across reports.
// Only the last matched URL is cached, for consecutive API calls.
// Body strings borrow the input and must be copied if retained.
func scanRequests(f File, filter string, visit func(*Request, destination, operation)) int {
	filter = strings.ToLower(filter)
	suffix := "." + filter
	var scanner bodyScanner
	var last string
	var target destination
	matched := 0
	for i := range f.Log.Entries {
		req := &f.Log.Entries[i].Request
		raw := strings.TrimSpace(req.URL)
		if raw == "" {
			continue
		}
		if raw != last {
			u, err := url.Parse(raw)
			if err != nil {
				continue
			}
			host := strings.ToLower(u.Hostname())
			if host == "" || (filter != "" && host != filter && !strings.HasSuffix(host, suffix)) {
				continue
			}
			last = raw
			target = destination{host, u.EscapedPath()}
		}
		matched++
		var body operation
		if post := req.PostData; post != nil && strings.Contains(strings.ToLower(post.MimeType), "json") {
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

func requestHints(req *Request, body operation) hintSet {
	var hints hintSet
	for _, h := range req.Headers {
		name := strings.TrimSpace(h.Name)
		// Skip allocating a lowercase copy for common header spellings.
		switch name {
		case "Authorization", "Cookie", "X-CSRF-Token", "X-XSRF-Token":
		default:
			name = strings.ToLower(name)
		}
		switch name {
		case "Authorization", "authorization":
			hints |= authHint
		case "Cookie", "cookie":
			hints |= cookieHint
		case "X-CSRF-Token", "X-XSRF-Token", "x-csrf-token", "x-xsrf-token":
			hints |= csrfHint
		}
	}
	if len(req.Cookies) > 0 {
		hints |= cookieHint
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
