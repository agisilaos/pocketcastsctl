package har

import (
	"cmp"
	"slices"
	"strings"
)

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

func GraphQLOpsFile(path string, opts ReportOptions) (GraphQLOpsSummary, error) {
	f, err := ReadFile(path)
	if err != nil {
		return GraphQLOpsSummary{}, err
	}
	return GraphQLOps(f, opts), nil
}

func GraphQLOps(f File, opts ReportOptions) GraphQLOpsSummary {
	hostFilter := strings.TrimSpace(opts.Host)
	type key struct{ op, path string }
	type group struct {
		count int
		keys  map[string]struct{}
	}
	groups := make(map[key]*group)
	unknown := make(map[string]bool)
	matched := scanRequests(f, opts, bodyScanner{}, func(_ *Request, target destination, body operation) {
		switch body.kind {
		case notGraphQL:
			return
		case unnamedGraphQL:
			if !opts.countedOnly() {
				unknown[target.path] = true
			}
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
		if g.count < opts.MinCount {
			continue
		}
		op := GraphQLOp{OperationName: k.op, Path: k.path, Count: g.count}
		if g.keys != nil {
			op.VariableKeys = make([]string, 0, len(g.keys))
			for name := range g.keys {
				op.VariableKeys = append(op.VariableKeys, name)
			}
			slices.Sort(op.VariableKeys)
		}
		out = append(out, op)
	}
	slices.SortFunc(out, func(a, b GraphQLOp) int {
		if order := opts.rank(a.Count, b.Count); order != 0 {
			return order
		}
		if a.Path != b.Path {
			return cmp.Compare(a.Path, b.Path)
		}
		return cmp.Compare(a.OperationName, b.OperationName)
	})

	var unknownOut []GraphQLHit
	if len(unknown) > 0 {
		unknownOut = make([]GraphQLHit, 0, len(unknown))
		for path := range unknown {
			unknownOut = append(unknownOut, GraphQLHit{Path: path})
		}
		slices.SortFunc(unknownOut, func(a, b GraphQLHit) int { return cmp.Compare(a.Path, b.Path) })
	}

	return GraphQLOpsSummary{
		HostFilter: hostFilter,
		Total:      len(f.Log.Entries),
		Matched:    matched,
		Ops:        out[:opts.size(len(out))],
		Unknown:    unknownOut,
	}
}

func FormatGraphQLOpsText(s GraphQLOpsSummary) string {
	var b strings.Builder
	b.Grow(96 + 32*len(s.Ops) + 16*len(s.Unknown))
	writeReportHeader(&b, s.Total, s.HostFilter, s.Matched)
	if len(s.Ops) == 0 {
		b.WriteString("\nNo GraphQL operations found (by operationName).\n")
	} else {
		b.WriteString("\nGraphQL operations:\n")
	}
	for _, op := range s.Ops {
		b.WriteString("- ")
		b.WriteString(reportField(op.Path))
		b.WriteByte(' ')
		b.WriteString(reportField(op.OperationName))
		writeCount(&b, op.Count)
		if len(op.VariableKeys) > 0 {
			b.WriteString(" vars=")
			writeCommaList(&b, op.VariableKeys)
		}
		b.WriteByte('\n')
	}
	if len(s.Unknown) > 0 {
		b.WriteString("\nGraphQL-like JSON without operationName:\n")
		for _, u := range s.Unknown {
			b.WriteString("- ")
			b.WriteString(reportField(u.Path))
			b.WriteByte('\n')
		}
	}
	return b.String()
}
