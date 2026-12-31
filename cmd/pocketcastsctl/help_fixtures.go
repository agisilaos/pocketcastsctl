package main

import (
	"maps"
	"slices"
)

// Each schema node belongs to one path. Rebuilding with one replacement
// keeps cases independent, even when the target is itself a container.
func (s *reportSchema) fixture(key string, target *reportSchema, replacement any) any {
	if s == target {
		return replacement
	}
	switch s.Type[0] {
	case "object":
		record := make(map[string]any, len(s.Properties))
		for name, child := range s.Properties {
			record[name] = child.fixture(name, target, replacement)
		}
		return record
	case "array":
		if s.Items != nil {
			return []any{s.Items.fixture(key, target, replacement)}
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

func (s *reportSchema) invalidFixtures() []invalidFixture {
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
				Input: s.fixture("", field, value),
				Issue: fixtureIssue{Path: next, Expected: field.Type, Actual: actual},
			})
			visit(field, next)
		}
	}
	visit(s, nil)
	return cases
}
