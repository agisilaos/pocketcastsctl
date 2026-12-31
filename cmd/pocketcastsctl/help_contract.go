package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type reportSchema struct {
	Type        []string                 `json:"type"`
	Description string                   `json:"description,omitempty"`
	Properties  map[string]*reportSchema `json:"properties,omitempty"`
	Required    []string                 `json:"required,omitempty"`
	Items       *reportSchema            `json:"items,omitempty"`
}

// Paths use a leading dot, dotted members and [] for array elements.
func (s *reportSchema) add(field jsonField, leaf *reportSchema) {
	for path := strings.TrimPrefix(field.path, "."); path != ""; {
		part, rest, more := strings.Cut(path, ".")
		path = rest
		key, array := strings.CutSuffix(part, "[]")
		if key != "" {
			if s.Properties == nil {
				s.Properties = make(map[string]*reportSchema)
			}
			if s.Properties[key] == nil {
				if more {
					s.Properties[key] = &reportSchema{}
				} else {
					s.Properties[key] = leaf
				}
			}
			if !more && !strings.HasSuffix(field.kind, "?") {
				s.Required = append(s.Required, key)
			}
			s = s.Properties[key]
		}
		if array {
			if s.Items == nil {
				s.Type = []string{"array"}
				s.Items = &reportSchema{Type: []string{"object"}}
			}
			s = s.Items
		}
	}
	s.Type = leaf.Type
	s.Description = field.note
}

func contractTerms() []string {
	terms := []string{"--jsonl"}
	for _, section := range fieldGuide {
		for _, cmd := range section.commands {
			terms = append(terms, commandSelector(cmd))
		}
		terms = append(terms, strings.Fields(section.modes())...)
	}
	for _, table := range plainTables {
		for _, f := range table.fields {
			terms = append(terms, "key."+f.name)
		}
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}

func schemaFor(words []string) (*reportSchema, error) {
	var command string
	var modes, keys []string
	for _, word := range words {
		switch {
		case strings.HasPrefix(word, "cmd.") && word != "cmd." && command == "":
			command = strings.ReplaceAll(strings.TrimPrefix(word, "cmd."), ".", " ")
		case strings.HasPrefix(word, "key."):
			keys = append(keys, strings.TrimPrefix(word, "key."))
		case strings.HasPrefix(word, "--"):
			modes = append(modes, word)
		default:
			return nil, fmt.Errorf("use one cmd. selector and the report options")
		}
	}
	if command == "" {
		return nil, fmt.Errorf("choose a report with cmd. followed by its name, for example cmd.now")
	}
	if slices.Equal(modes, []string{"--jsonl"}) {
		return rowSchema(command, keys)
	}
	if len(keys) > 0 {
		return nil, fmt.Errorf("use key. selectors only with --jsonl")
	}
	if len(modes) == 0 || len(modes) == 1 && (modes[0] == "--offline" || modes[0] == "--saved" || modes[0] == "--list") {
		modes = append(modes, "--json")
	}
	slices.Sort(modes)
	root := &reportSchema{Type: []string{"object"}}
	for _, section := range fieldGuide {
		if !slices.Contains(section.commands, command) {
			continue
		}
		options := strings.Fields(section.modes())
		slices.Sort(options)
		if !slices.Equal(options, modes) {
			continue
		}
		// Allocate the section's field nodes together. Each path still owns
		// its type and description, including parents with nested fields.
		nodes := schemaNodes(len(section.fields))
		for i, field := range section.fields {
			nodes[i].setType(strings.TrimSuffix(field.kind, "?"))
			root.add(field, &nodes[i])
		}
	}
	if root.Properties == nil && root.Items == nil {
		return nil, fmt.Errorf("no matching report, check the command and options with help --fields")
	}
	return root, nil
}

// Allocate nodes and their common single-type slices in two blocks.
func schemaNodes(n int) []reportSchema {
	nodes := make([]reportSchema, n)
	types := make([]string, n)
	for i := range nodes {
		// Cap each slice so appending cannot overwrite a neighboring field.
		nodes[i].Type = types[i : i : i+1]
	}
	return nodes
}

func (s *reportSchema) setType(kind string) {
	if strings.Contains(kind, "|") {
		s.Type = strings.Split(kind, "|")
	} else {
		s.Type = append(s.Type[:0], kind)
	}
}

func rowSchema(command string, keys []string) (*reportSchema, error) {
	layout, ok := plainTables[command]
	if !ok {
		return nil, fmt.Errorf("choose cmd.queue or cmd.queue.shows for --jsonl")
	}
	n := len(keys)
	if n == 0 {
		n = layout.defaults
	}
	invalid := func() error { return fmt.Errorf("choose distinct columns from %s", strings.Join(layout.names(), ", ")) }
	if n > len(layout.fields) {
		return nil, invalid()
	}
	root := &reportSchema{Type: []string{"object"}, Required: make([]string, 0, n), Properties: make(map[string]*reportSchema, n)}
	nodes := schemaNodes(n)
	for i := range n {
		field := layout.fields[i]
		if len(keys) > 0 {
			idx := slices.IndexFunc(layout.fields, func(f plainField) bool { return f.name == keys[i] })
			if idx < 0 || root.Properties[keys[i]] != nil {
				return nil, invalid()
			}
			field = layout.fields[idx]
		}
		root.Required = append(root.Required, field.name)
		nodes[i].setType(columnType(command, field.name))
		nodes[i].Description = field.note
		root.Properties[field.name] = &nodes[i]
	}
	return root, nil
}

func (cli commandHost) printContract(words []string, mode string) int {
	schema, err := schemaFor(words)
	if err != nil {
		cli.errf("help: %v\n", err)
		return 2
	}
	var payload any = schema
	var program string
	switch {
	case mode == "--fixture":
		input := schema.fixture("")
		if slices.Contains(words, "--jsonl") {
			return cli.outputStatus("help", json.NewEncoder(cli.checkedStdout()).Encode(input))
		}
		return cli.renderJSON("help", input)
	case mode == "--invalid-fixtures":
		return cli.renderJSON("help", schema.invalidFixtures())
	case mode == "--schema":
		return cli.renderJSON("help", schema)
	case mode == "--sqlite" || mode == "--jq-rows":
		_, err = cli.checkedStdout().WriteString(schema.tableQuery(mode, slices.Contains(words, "--jsonl")))
		return cli.outputStatus("help", err)
	case mode == "--jq-pick":
		program = reportProjection + "checked(false)\n"
	case mode == "--jq-mask":
		program = reportProjection + "checked(true)\n"
	case mode == "--jq-errors":
		program = reportIssues + "[issues(%s; [])]\n"
	case reportValidators[mode] != "":
		schema.omitDescriptions()
		program = reportValidators[mode]
	case reportStreams[mode] != "":
		payload = schema.shape()
		program = reportStreams[mode]
	default:
		_, err = cli.checkedStdout().WriteString(schema.declarations(mode))
		return cli.outputStatus("help", err)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		cli.errf("help: %v\n", err)
		return 1
	}
	_, err = fmt.Fprintf(cli.checkedStdout(), program, data)
	return cli.outputStatus("help", err)
}

// Only schema keys and array indices enter the diagnostic path. Do not
// include values from the user's report, even when the input is malformed.
const reportIssues = `def issues($s; $p):
  type as $actual |
  if ($s.type | index($actual)) == null then
    {path: $p, expected: $s.type, actual: $actual}
  elif $actual == "array" and $s.items != null then
    range(0; length) as $i | .[$i] | issues($s.items; $p + [$i])
  elif $actual == "object" then
    ($s.properties // {} | keys[]) as $k |
    $s.properties[$k] as $child |
    if has($k) then .[$k] | issues($child; $p + [$k])
    elif ($s.required // [] | index($k)) != null then
      {path: ($p + [$k]), expected: $child.type, actual: "missing"}
    else empty end
  else empty end;
`

// Rebuild records from schema keys. A free-form map or a list without
// a member schema is a single value, never a source of field names.
const reportProjection = reportIssues + `def project($s; $mask):
  if . == null then null
  elif $s.items != null then map(project($s.items; $mask))
  elif $s.properties != null then
    . as $record |
    reduce ($s.properties | keys[]) as $key ({};
      if ($record | has($key)) then
        .[$key] = ($record[$key] | project($s.properties[$key]; $mask))
      else . end)
  elif $mask then
    if type == "string" then ""
    elif type == "number" then 0
    elif type == "boolean" then false
    elif type == "array" then map("")
    else {} end
  else . end;
def checked($mask):
  %s as $schema |
  if any(issues($schema; []); true) then "report shape mismatch, check with --jq-errors\n" | halt_error(5)
  else project($schema; $mask) end;
`
