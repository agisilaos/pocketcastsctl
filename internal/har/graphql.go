package har

import (
	"fmt"
	"sort"
	"strings"
)

type GraphQLOpsOptions struct {
	Host string
}

type GraphQLOpsSummary struct {
	HostFilter string       `json:"hostFilter"`
	Total      int          `json:"total"`
	Matched    int          `json:"matched"`
	Ops        []GraphQLOp  `json:"ops"`
	Unknown    []GraphQLHit `json:"unknown,omitempty"`
}

type GraphQLOp struct {
	OperationName string   `json:"operationName"`
	Path          string   `json:"path"`
	Count         int      `json:"count"`
	VariableKeys  []string `json:"variableKeys,omitempty"`
}

type GraphQLHit struct {
	Path string `json:"path"`
}

func GraphQLOpsFile(path string, opts GraphQLOpsOptions) (GraphQLOpsSummary, error) {
	f, err := ReadFile(path)
	if err != nil {
		return GraphQLOpsSummary{}, err
	}
	return GraphQLOps(f, opts), nil
}

func GraphQLOps(f File, opts GraphQLOpsOptions) GraphQLOpsSummary {
	hostFilter := strings.TrimSpace(opts.Host)
	type key struct{ op, path string }
	type group struct {
		count int
		keys  map[string]struct{}
	}
	groups := make(map[key]*group)
	unknown := make(map[string]bool)
	matched := scanRequests(f, hostFilter, func(_ *Request, target destination, body operation) {
		switch body.kind {
		case notGraphQL:
			return
		case unnamedGraphQL:
			unknown[target.path] = true
			return
		}
		k := key{body.name, target.path}
		g := groups[k]
		if g == nil {
			g = &group{}
			// Keep absent variables distinct from an explicitly empty first object.
			if body.keys != nil {
				g.keys = make(map[string]struct{}, len(body.keys))
			}
			groups[key{strings.Clone(body.name), target.path}] = g
		}
		g.count++
		if len(body.keys) > 0 && g.keys == nil {
			g.keys = make(map[string]struct{}, len(body.keys))
		}
		for name := range body.keys {
			if _, exists := g.keys[name]; !exists {
				g.keys[strings.Clone(name)] = struct{}{}
			}
		}
	})
	out := make([]GraphQLOp, 0, len(groups))
	for k, g := range groups {
		op := GraphQLOp{OperationName: k.op, Path: k.path, Count: g.count}
		if g.keys != nil {
			op.VariableKeys = make([]string, 0, len(g.keys))
			for name := range g.keys {
				op.VariableKeys = append(op.VariableKeys, name)
			}
			sort.Strings(op.VariableKeys)
		}
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].OperationName < out[j].OperationName
	})

	var unknownOut []GraphQLHit
	for path := range unknown {
		unknownOut = append(unknownOut, GraphQLHit{Path: path})
	}

	sort.Slice(unknownOut, func(i, j int) bool { return unknownOut[i].Path < unknownOut[j].Path })

	return GraphQLOpsSummary{
		HostFilter: hostFilter,
		Total:      len(f.Log.Entries),
		Matched:    matched,
		Ops:        out,
		Unknown:    unknownOut,
	}
}

func FormatGraphQLOpsText(s GraphQLOpsSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Total entries: %d\n", s.Total)
	if s.HostFilter != "" {
		fmt.Fprintf(&b, "Matched host %q: %d\n", s.HostFilter, s.Matched)
	} else {
		fmt.Fprintf(&b, "Matched: %d\n", s.Matched)
	}
	if len(s.Ops) == 0 {
		b.WriteString("\nNo GraphQL operations found (by operationName).\n")
	} else {
		b.WriteString("\nGraphQL operations:\n")
	}
	for _, op := range s.Ops {
		varKeys := ""
		if len(op.VariableKeys) > 0 {
			varKeys = " vars=" + strings.Join(op.VariableKeys, ",")
		}
		fmt.Fprintf(&b, "- %s %s (%d)%s\n", op.Path, op.OperationName, op.Count, varKeys)
	}
	if len(s.Unknown) > 0 {
		b.WriteString("\nGraphQL-like JSON without operationName:\n")
		seen := map[string]bool{}
		for _, u := range s.Unknown {
			if seen[u.Path] {
				continue
			}
			seen[u.Path] = true
			fmt.Fprintf(&b, "- %s\n", u.Path)
		}
	}
	return b.String()
}
