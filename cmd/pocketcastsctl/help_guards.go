package main

import (
	"strconv"
	"strings"
)

// The directory contains simple member paths, array traversals and an
// optional root .[]. Test containers first so malformed inputs yield false.
func (section fieldSection) guard(field jsonField) string {
	path, kind := field.path, field.kind
	test := guardType(kind)
	for {
		dot := strings.LastIndexByte(path, '.')
		key := path[dot+1:]
		test = guardMember(key, kind, test)
		if dot == 0 {
			return test
		}
		path = path[:dot]
		if path == ".[]" {
			return guardArray(test)
		}
		parent, array := strings.CutSuffix(path, "[]")
		if array {
			test = guardArray(test)
		}
		path = parent
		kind = ""
		for _, f := range section.fields {
			if f.path == path {
				kind = f.kind
				break
			}
		}
	}
}

func guardArray(test string) string {
	return `type == "array" and all(.[]; ` + test + ")"
}

func guardType(kind string) string {
	base, nullable := strings.CutSuffix(strings.TrimSuffix(kind, "?"), "|null")
	test := "type == " + strconv.Quote(base)
	if nullable {
		return test + ` or type == "null"`
	}
	return test
}

func guardMember(key, kind, test string) string {
	name := strconv.Quote(key)
	value := "(.[" + name + "] | " + test + ")"
	if strings.HasSuffix(kind, "?") {
		return `type == "object" and ((has(` + name + ") | not) or " + value + ")"
	}
	return `type == "object" and has(` + name + ") and " + value
}
