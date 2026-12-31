package main

import (
	"maps"
	"slices"
)

func (s *reportSchema) fixture(key string) any {
	switch s.Type[0] {
	case "object":
		record := make(map[string]any, len(s.Properties))
		for name, child := range s.Properties {
			record[name] = child.fixture(name)
		}
		return record
	case "array":
		if s.Items != nil {
			return []any{s.Items.fixture(key)}
		}
		return []string{"example"}
	case "number":
		return 1
	case "boolean":
		return false
	default:
		return "example-" + key
	}
}

type fixtureIssue struct {
	Path     []any    `json:"path"`
	Expected []string `json:"expected"`
	Actual   string   `json:"actual"`
}

type invalidFixture struct {
	Input any          `json:"input"`
	Issue fixtureIssue `json:"issue"`
}

// Cases are read-only until encoded. Copy just the containers along the
// changed path and share all other branches of the synthetic report.
func replaceFixture(input any, path []any, value any) any {
	if len(path) == 0 {
		return value
	}
	if index, ok := path[0].(int); ok {
		items := slices.Clone(input.([]any))
		items[index] = replaceFixture(items[index], path[1:], value)
		return items
	}
	key := path[0].(string)
	record := maps.Clone(input.(map[string]any))
	record[key] = replaceFixture(record[key], path[1:], value)
	return record
}

func (s *reportSchema) invalidFixtures() []invalidFixture {
	input := s.fixture("")
	var cases []invalidFixture
	var visit func(*reportSchema, []any)
	visit = func(node *reportSchema, path []any) {
		if node.Items != nil {
			visit(node.Items, append(path, 0))
			return
		}
		for _, key := range slices.Sorted(maps.Keys(node.Properties)) {
			field := node.Properties[key]
			next := slices.Concat(path, []any{key})
			var value any
			actual := "null"
			if slices.Contains(field.Type, "null") {
				value, actual = "wrong type", "string"
				if slices.Contains(field.Type, "string") {
					value, actual = false, "boolean"
				}
			}
			cases = append(cases, invalidFixture{
				Input: replaceFixture(input, next, value),
				Issue: fixtureIssue{Path: next, Expected: field.Type, Actual: actual},
			})
			visit(field, next)
		}
	}
	visit(s, nil)
	return cases
}
