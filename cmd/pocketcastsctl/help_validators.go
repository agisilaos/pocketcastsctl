package main

// The exporter owns this schema. Keep human-facing descriptions in the
// field guide and schema export, outside the generated runtime modules.
func (s *reportSchema) omitDescriptions() {
	s.Description = ""
	if s.Items != nil {
		s.Items.omitDescriptions()
	}
	for _, field := range s.Properties {
		field.omitDescriptions()
	}
}

// These modules accept parsed JSON values. Like --jq-errors they only
// report known keys, array indexes and types, never the input values.
var reportValidators = map[string]string{
	"--python-errors": `"""Check parsed JSON with issues(value) or make a masked copy with mask(value)."""
import json

_SCHEMA = json.loads(%q)
_TYPES = {dict: "object", list: "array", str: "string", bool: "boolean",
          int: "number", float: "number", type(None): "null"}


def issues(value):
    """Return one diagnostic per missing or mistyped field."""
    errors = []

    def visit(node, item, path):
        actual = _TYPES[type(item)]
        if actual not in node["type"]:
            errors.append({"path": path, "expected": node["type"].copy(), "actual": actual})
        elif actual == "array" and "items" in node:
            for index, entry in enumerate(item):
                visit(node["items"], entry, path + [index])
        elif actual == "object":
            for key, child in node.get("properties", {}).items():
                if key in item:
                    visit(child, item[key], path + [key])
                elif key in node.get("required", ()):
                    errors.append({"path": path + [key], "expected": child["type"].copy(),
                                   "actual": "missing"})

    visit(_SCHEMA, value, [])
    return errors


def mask(value):
    """Replace values in a new report. Field presence and list lengths remain visible."""
    if issues(value):
        raise ValueError("report shape mismatch")

    def copy(node, item):
        if item is None:
            return None
        if "items" in node:
            return [copy(node["items"], entry) for entry in item]
        if "properties" in node:
            return {key: copy(child, item[key])
                    for key, child in node["properties"].items() if key in item}
        if isinstance(item, list):
            return [""] * len(item)
        if isinstance(item, dict):
            return {}
        return type(item)()

    return copy(_SCHEMA, value)
`,
	"--js-errors": `const schema = %s;

// Pass a parsed JSON report. An empty array means no shape errors.
export function issues(value) {
  const errors = [];
  function visit(node, item, path) {
    const actual = item === null ? "null" : Array.isArray(item) ? "array" : typeof item;
    if (!node.type.includes(actual)) {
      errors.push({path, expected: [...node.type], actual});
    } else if (actual === "array" && node.items) {
      item.forEach((entry, index) => visit(node.items, entry, [...path, index]));
    } else if (actual === "object") {
      for (const [key, child] of Object.entries(node.properties ?? {})) {
        if (Object.hasOwn(item, key)) {
          visit(child, item[key], [...path, key]);
        } else if (node.required?.includes(key)) {
          errors.push({path: [...path, key], expected: [...child.type], actual: "missing"});
        }
      }
    }
  }
  visit(schema, value, []);
  return errors;
}

// Return a new report. Field presence and list lengths remain visible.
export function mask(value) {
  if (issues(value).length) throw new TypeError("report shape mismatch");

  function copy(node, item) {
    if (item === null) return null;
    if (node.items) return item.map(entry => copy(node.items, entry));
    if (node.properties) {
      const result = {};
      for (const [key, child] of Object.entries(node.properties)) {
        if (Object.hasOwn(item, key)) result[key] = copy(child, item[key]);
      }
      return result;
    }
    if (Array.isArray(item)) return Array(item.length).fill("");
    if (typeof item === "object") return {};
    if (typeof item === "boolean") return false;
    return typeof item === "number" ? 0 : "";
  }
  return copy(schema, value);
}
`,
}
