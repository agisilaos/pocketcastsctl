package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Emit child types first so Python can evaluate every annotation at import.
// Names come from the built-in report directory, never from user input.
type typeWriter struct {
	out    strings.Builder
	python bool
}

func (s *reportSchema) declarations(mode string) string {
	w := typeWriter{python: mode == "--python"}
	if w.python {
		w.out.WriteString("import typing\n\n")
	}
	if s.Items == nil {
		w.record(s, "Report")
	} else {
		w.record(s.Items, "ReportItem")
		if w.python {
			w.out.WriteString("Report: typing.TypeAlias = list[ReportItem]\n")
		} else {
			w.out.WriteString("export type Report = ReportItem[];\n")
		}
	}
	return w.out.String()
}

func (w *typeWriter) record(s *reportSchema, name string) {
	var fields strings.Builder
	for _, key := range slices.Sorted(maps.Keys(s.Properties)) {
		child := s.Properties[key]
		kind := w.value(child, name+"_"+key, key)
		optional := !slices.Contains(s.Required, key)
		if w.python {
			fmt.Fprintf(&fields, "    # %s\n", child.Description)
			if optional {
				kind = "typing.NotRequired[" + kind + "]"
			}
			fmt.Fprintf(&fields, "    %q: %s,\n", key, kind)
		} else {
			fmt.Fprintf(&fields, "  /** %s */\n", strings.ReplaceAll(child.Description, "*/", "* /"))
			suffix := ""
			if optional {
				suffix = "?"
			}
			fmt.Fprintf(&fields, "  %q%s: %s;\n", key, suffix, kind)
		}
	}
	if w.python {
		fmt.Fprintf(&w.out, "%s = typing.TypedDict(%q, {\n%s})\n\n", name, name, fields.String())
	} else {
		fmt.Fprintf(&w.out, "export type %s = {\n%s};\n\n", name, fields.String())
	}
}

func (w *typeWriter) value(s *reportSchema, name, key string) string {
	kind := s.Type[0]
	switch kind {
	case "array":
		item := "string"
		if w.python {
			item = "str"
		}
		if s.Items != nil {
			item = name + "_item"
			w.record(s.Items, item)
		}
		if w.python {
			kind = "list[" + item + "]"
		} else {
			kind = item + "[]"
		}
	case "object":
		if len(s.Properties) > 0 {
			w.record(s, name)
			kind = name
		} else if w.python {
			kind = "dict[str, str]"
		} else {
			kind = "Record<string, string>"
		}
	case "number":
		if w.python {
			kind = "int"
			if key == "progress_percent" {
				kind = "float"
			}
		}
	case "boolean":
		if w.python {
			kind = "bool"
		}
	case "string":
		if w.python {
			kind = "str"
		}
	}
	if slices.Contains(s.Type, "null") {
		if w.python {
			kind += " | None"
		} else {
			kind += " | null"
		}
	}
	return kind
}
