package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Use one row per top-level record. Names and paths are built exclusively
// from the report directory. Input data stays in jq or a bound SQL value.
func (s *reportSchema) tableQuery(mode string, jsonLines bool) string {
	row := s
	if s.Items != nil {
		row = s.Items
	}
	keys := row.Required
	if !jsonLines {
		keys = slices.Sorted(maps.Keys(row.Properties))
	}
	var columns []string
	var visit func(*reportSchema, []string, string)
	visit = func(record *reportSchema, keys []string, prefix string) {
		for _, key := range keys {
			child := record.Properties[key]
			path := prefix + key
			label := path
			if child.Type[0] == "object" || child.Items != nil {
				label += ".count"
			}
			if mode == "--sqlite" {
				columns = append(columns, fmt.Sprintf("  %s AS %q", child.sqliteCell(path), label))
			} else {
				columns = append(columns, fmt.Sprintf("  %q: (%s)", label, child.jqCell(path)))
			}
			if child.Items != nil {
				visit(child.Items, slices.Sorted(maps.Keys(child.Items.Properties)), path+"[].")
			} else if len(child.Properties) > 0 {
				visit(child, slices.Sorted(maps.Keys(child.Properties)), path+".")
			}
		}
	}
	visit(row, keys, "")
	if mode == "--sqlite" {
		source := "(SELECT :report AS value) AS r WHERE json_type(:report) = 'object'"
		if s.Items != nil {
			source = "json_each(:report) AS r WHERE json_type(:report) = 'array' AND r.type = 'object' ORDER BY r.key"
		}
		return "SELECT\n" + strings.Join(columns, ",\n") + "\nFROM " + source + ";\n"
	}
	start := ""
	if s.Items != nil {
		start = "if type == \"array\" then .[] else error(\"expected an array\") end |\n"
	}
	return start + "if type != \"object\" then error(\"expected a record\") else {\n" + strings.Join(columns, ",\n") + "\n} end\n"
}

func (s *reportSchema) jqCell(path string) string {
	parent, child, array := strings.Cut(path, "[].")
	if array {
		return "." + parent + " | if . == null then null else map(." + child + ") end"
	}
	if s.Type[0] == "object" || s.Items != nil {
		return "." + path + " | if . == null then null else length end"
	}
	return "." + path
}

func (s *reportSchema) sqliteCell(path string) string {
	parent, child, array := strings.Cut(path, "[].")
	if array {
		// Preserve positions (including absent hints) without multiplying rows.
		return fmt.Sprintf(`CASE WHEN json_type(r.value, '$.%[1]s') = 'array' THEN (
    SELECT json_group_array(json_extract(item, '$.%[2]s'))
    FROM (SELECT value AS item FROM json_each(r.value, '$.%[1]s') ORDER BY key)
  ) END`, parent, child)
	}
	if s.Items != nil {
		return fmt.Sprintf("CASE WHEN json_type(r.value, '$.%[1]s') = 'array' THEN json_array_length(r.value, '$.%[1]s') END", path)
	}
	if s.Type[0] == "object" {
		return fmt.Sprintf("CASE WHEN json_type(r.value, '$.%[1]s') = 'object' THEN (SELECT count(*) FROM json_each(r.value, '$.%[1]s')) END", path)
	}
	return fmt.Sprintf("json_extract(r.value, '$.%s')", path)
}
