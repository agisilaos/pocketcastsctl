package har

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

type graphqlKind uint8

const (
	notGraphQL graphqlKind = iota
	unnamedGraphQL
	namedGraphQL
)

type operation struct {
	json bool
	kind graphqlKind
	name string
	keys map[string]struct{}
}

// A report owns its scanner. Consume each operation before scanning the next
// body, since the scanner reuses its set of variable names.
type bodyScanner struct {
	skipVariables bool
	buf           []byte
	names         map[string]struct{}
}

// Validate the document before scanning selected fields. Leave escape
// decoding and invalid UTF-8 replacement to encoding/json.
func (b *bodyScanner) inspectBody(text string) operation {
	// Only objects can carry operation metadata. Strip JSON whitespace only.
	text = strings.TrimLeft(text, " \t\r\n")
	if len(text) == 0 || text[0] != '{' {
		return operation{}
	}
	b.buf = append(b.buf[:0], text...)
	if !json.Valid(b.buf) {
		return operation{}
	}
	return b.scanObject(text)
}

func skipSpace(s string) string {
	for len(s) > 0 && s[0] <= ' ' {
		s = s[1:]
	}
	return s
}

// readString returns a complete quoted token from validated JSON.
// Only an odd run of preceding backslashes escapes a quote.
func readString(s string) (string, string) {
	for start := 1; ; {
		end := start + strings.IndexByte(s[start:], '"')
		i := end
		for s[i-1] == '\\' {
			i--
		}
		if (end-i)%2 == 0 {
			return s[:end+1], s[end+1:]
		}
		start = end + 1
	}
}

// Only decode strings that can influence the report. An absent token
// represents a missing or non-string field.
func decodeToken(token string, plain bool) string {
	if token == "" {
		return ""
	}
	raw := token[1 : len(token)-1]
	if plain || !strings.Contains(raw, "\\") && utf8.ValidString(raw) {
		return raw
	}
	var value string
	if err := json.Unmarshal([]byte(token), &value); err != nil {
		return ""
	}
	return value
}

// Do not keep clearing a large table on every small request after an
// unusually wide variables object. The limit affects reuse only.
func (b *bodyScanner) resetNames() map[string]struct{} {
	if b.names == nil || len(b.names) > 16 {
		b.names = make(map[string]struct{})
	} else {
		clear(b.names)
	}
	return b.names
}

// scanObject requires valid JSON. Object keys are the only
// strings followed by a colon. Later fields override earlier ones, as when
// decoding into map[string]any.
func (b *bodyScanner) scanObject(s string) operation {
	plain := !strings.Contains(s, "\\") && utf8.ValidString(s)
	var name, query string
	var keys map[string]struct{}
	depth := 0
	inVariables := false
	for len(s) > 0 {
		switch s[0] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 1 {
				inVariables = false
			}
		case '"':
			token, rest := readString(s)
			s = skipSpace(rest)
			if len(s) == 0 || s[0] != ':' {
				continue
			}
			s = skipSpace(s[1:])
			if depth == 2 && inVariables {
				keys[decodeToken(token, plain)] = struct{}{}
			}
			if depth != 1 {
				continue
			}
			switch field := decodeToken(token, plain); field {
			case "operationName", "query":
				var value string
				if s[0] == '"' {
					value, s = readString(s)
				}
				if field == "operationName" {
					name = value
				} else {
					query = value
				}
			case "variables":
				keys = nil
				inVariables = !b.skipVariables && s[0] == '{'
				if inVariables {
					keys = b.resetNames()
				}
			}
			continue
		case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			// json.Valid permits numbers outside the float64 range accepted by
			// json.Unmarshal into any, even in otherwise ignored fields.
			end := strings.IndexAny(s, ",}] \r\n\t")
			// With no exponent, at most 308 JSON bytes cannot overflow a float64.
			if end > 308 || strings.ContainsAny(s[:end], "eE") {
				if _, err := strconv.ParseFloat(s[:end], 64); err != nil {
					return operation{}
				}
			}
			s = s[end:]
			continue
		}
		s = s[1:]
	}
	if name := decodeToken(name, plain); strings.TrimSpace(name) != "" {
		return operation{kind: namedGraphQL, name: name, keys: keys}
	}
	if strings.TrimSpace(decodeToken(query, plain)) != "" {
		return operation{kind: unnamedGraphQL}
	}
	return operation{}
}
