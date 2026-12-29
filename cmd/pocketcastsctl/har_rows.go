package main

import (
	"encoding/json"
	"fmt"

	"pocketcastsctl/internal/har"
)

// The last column is a JSON array, so keys with commas, tabs or quotes
// round-trip. No request values or body text enter either projection.
func writeEndpointRows(out *checkedWriter, sum har.Summary) error {
	enc := json.NewEncoder(out)
	for _, ep := range sum.Endpoints {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%d\t", displayField(ep.Host), displayField(ep.Method), displayField(ep.Path), ep.Count); err != nil {
			return err
		}
		if err := writeNames(enc, ep.Hints); err != nil {
			return err
		}
	}
	return nil
}

func writeGraphQLRows(out *checkedWriter, sum har.GraphQLOpsSummary) error {
	enc := json.NewEncoder(out)
	for _, op := range sum.Ops {
		if _, err := fmt.Fprintf(out, "named\t%s\t%s\t%d\t", displayField(op.Path), displayField(op.OperationName), op.Count); err != nil {
			return err
		}
		if err := writeNames(enc, op.VariableKeys); err != nil {
			return err
		}
	}
	// Unknown paths are deduplicated and carry no request count.
	for _, hit := range sum.Unknown {
		if _, err := fmt.Fprintf(out, "unnamed\t%s\t\t\t[]\n", displayField(hit.Path)); err != nil {
			return err
		}
	}
	return nil
}

func writeNames(enc *json.Encoder, names []string) error {
	if names == nil {
		names = []string{}
	}
	return enc.Encode(names)
}
