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
func (s *reportSchema) add(field jsonField) {
	for path := strings.TrimPrefix(field.path, "."); path != ""; {
		part, rest, more := strings.Cut(path, ".")
		path = rest
		key, array := strings.CutSuffix(part, "[]")
		if key != "" {
			if s.Properties == nil {
				s.Properties = make(map[string]*reportSchema)
			}
			if s.Properties[key] == nil {
				s.Properties[key] = &reportSchema{}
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
	s.Type = strings.Split(strings.TrimSuffix(field.kind, "?"), "|")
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
	if len(modes) == 0 || len(modes) == 1 && (modes[0] == "--saved" || modes[0] == "--list") {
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
		for _, field := range section.fields {
			root.add(field)
		}
	}
	if root.Properties == nil && root.Items == nil {
		return nil, fmt.Errorf("no matching report, check the command and options with help --fields")
	}
	return root, nil
}

func rowSchema(command string, keys []string) (*reportSchema, error) {
	layout, ok := plainTables[command]
	if !ok {
		return nil, fmt.Errorf("choose cmd.queue or cmd.queue.shows for --jsonl")
	}
	names := layout.names()
	if len(keys) == 0 {
		keys = names[:layout.defaults]
	}
	root := &reportSchema{Type: []string{"object"}}
	for _, key := range keys {
		i := slices.Index(names, key)
		if i < 0 || root.Properties[key] != nil {
			return nil, fmt.Errorf("choose distinct columns from %s", strings.Join(names, ", "))
		}
		root.add(jsonField{"." + key, columnType(command, key), layout.fields[i].note})
	}
	return root, nil
}

func (cli commandHost) printContract(words []string, mode string) int {
	schema, err := schemaFor(words)
	if err != nil {
		cli.errf("help: %v\n", err)
		return 2
	}
	switch mode {
	case "--schema":
		return cli.renderJSON("help", schema)
	case "--python", "--typescript":
		_, err = cli.checkedStdout().WriteString(schema.declarations(mode))
		return cli.outputStatus("help", err)
	}
	data, err := json.Marshal(schema)
	if err != nil {
		cli.errf("help: %v\n", err)
		return 1
	}
	_, err = fmt.Fprintf(cli.checkedStdout(), "%s[issues(%s; [])]\n", reportIssues, data)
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
