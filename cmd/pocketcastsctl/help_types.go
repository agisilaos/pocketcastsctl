package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type reportLanguage struct {
	recordStart, recordEnd                      string
	header, arrayAlias                          string
	text, integer, decimal, boolean, dictionary string
	arrayPrefix, arraySuffix, itemSuffix        string
}

var reportLanguages = map[string]reportLanguage{
	"--python": {
		header: "import typing\n\n", arrayAlias: "Report: typing.TypeAlias = list[ReportItem]\n",
		recordStart: "%s = typing.TypedDict(%[1]q, {\n", recordEnd: "})\n\n",
		text: "str", integer: "int", decimal: "float", boolean: "bool", dictionary: "dict[str, str]",
		arrayPrefix: "list[", arraySuffix: "]", itemSuffix: "_item",
	},
	"--typescript": {
		arrayAlias:  "export type Report = ReportItem[];\n",
		recordStart: "export type %s = {\n", recordEnd: "};\n\n",
		text: "string", integer: "number", decimal: "number", boolean: "boolean", dictionary: "Record<string, string>",
		arraySuffix: "[]", itemSuffix: "_item",
	},
	"--swift": {
		arrayAlias:  "typealias Report = [ReportItem]\n",
		recordStart: "struct %s: Decodable, Sendable {\n", recordEnd: "}\n\n",
		text: "String", integer: "Int64", decimal: "Double", boolean: "Bool", dictionary: "[String: String]",
		arrayPrefix: "[", arraySuffix: "]", itemSuffix: "Item",
	},
	"--go": {
		header: "package report\n\n", arrayAlias: "type Report = []ReportItem\n",
		recordStart: "type %s struct {\n", recordEnd: "}\n\n",
		text: "string", integer: "int64", decimal: "float64", boolean: "bool", dictionary: "map[string]string",
		arrayPrefix: "[]", itemSuffix: "Item",
	},
}

type typeWriter struct {
	out  strings.Builder
	mode string
	lang reportLanguage
}

func (s *reportSchema) declarations(mode string) string {
	w := typeWriter{mode: mode, lang: reportLanguages[mode]}
	w.out.WriteString(w.lang.header)
	if s.Items == nil {
		w.record(s, "Report")
	} else {
		w.record(s.Items, "ReportItem")
		w.out.WriteString(w.lang.arrayAlias)
	}
	return w.out.String()
}

func (w *typeWriter) childName(name, key string) string {
	if w.mode == "--go" || w.mode == "--swift" {
		return name + reportIdentifier(key, false)
	}
	return name + "_" + key
}

// Emit children first so Python can evaluate every annotation at import.
// Write each declaration directly to the shared buffer.
func (w *typeWriter) record(s *reportSchema, name string) {
	keys := slices.Sorted(maps.Keys(s.Properties))
	for _, key := range keys {
		child := s.Properties[key]
		if child.Items != nil {
			w.record(child.Items, w.childName(name, key)+w.lang.itemSuffix)
		} else if len(child.Properties) > 0 {
			w.record(child, w.childName(name, key))
		}
	}
	fmt.Fprintf(&w.out, w.lang.recordStart, name)
	for _, key := range keys {
		child := s.Properties[key]
		w.writeField(key, child, w.value(child, name, key), !slices.Contains(s.Required, key))
	}
	if w.mode == "--swift" {
		w.out.WriteString("\n    private enum CodingKeys: String, CodingKey {\n")
		for _, key := range keys {
			fmt.Fprintf(&w.out, "        case %s = %q\n", reportIdentifier(key, true), key)
		}
		w.out.WriteString("    }\n")
	}
	w.out.WriteString(w.lang.recordEnd)
}

func (w *typeWriter) writeField(key string, child *reportSchema, kind string, optional bool) {
	nullable := slices.Contains(child.Type, "null")
	switch w.mode {
	case "--python":
		if nullable {
			kind += " | None"
		}
		if optional {
			kind = "typing.NotRequired[" + kind + "]"
		}
		w.out.WriteString("    # " + child.Description + "\n    \"" + key + "\": " + kind + ",\n")
	case "--typescript":
		if nullable {
			kind += " | null"
		}
		suffix := ""
		if optional {
			suffix = "?"
		}
		w.out.WriteString("  /** " + strings.ReplaceAll(child.Description, "*/", "* /") + " */\n  \"" + key + "\"" + suffix + ": " + kind + ";\n")
	case "--go":
		if optional || nullable {
			kind = "*" + kind
		}
		tag := key
		if optional {
			tag += ",omitempty"
		}
		fmt.Fprintf(&w.out, "\t// %s\n\t%s %s `json:%q`\n", child.Description, reportIdentifier(key, false), kind, tag)
	case "--swift":
		if optional || nullable {
			kind += "?"
		}
		fmt.Fprintf(&w.out, "    /// %s\n    let %s: %s\n", child.Description, reportIdentifier(key, true), kind)
	}
}

func (w *typeWriter) value(s *reportSchema, name, key string) string {
	switch s.Type[0] {
	case "array":
		item := w.lang.text
		if s.Items != nil {
			item = w.childName(name, key) + w.lang.itemSuffix
		}
		return w.lang.arrayPrefix + item + w.lang.arraySuffix
	case "object":
		if len(s.Properties) > 0 {
			return w.childName(name, key)
		}
		return w.lang.dictionary
	case "number":
		if key == "progress_percent" {
			return w.lang.decimal
		}
		return w.lang.integer
	case "boolean":
		return w.lang.boolean
	default:
		return w.lang.text
	}
}

// Only built-in report keys are used as source identifiers.
func reportIdentifier(key string, lowerFirst bool) string {
	if lowerFirst && key == "guard" {
		return "guardFilter"
	}
	var b strings.Builder
	for word := range strings.SplitSeq(key, "_") {
		if word == "" {
			continue
		}
		if lowerFirst && b.Len() == 0 {
			b.WriteString(word)
			continue
		}
		switch word {
		case "api", "id", "jq", "ok", "url", "uuid":
			b.WriteString(strings.ToUpper(word))
		default:
			b.WriteString(strings.ToUpper(word[:1]))
			b.WriteString(word[1:])
		}
	}
	return b.String()
}
