package main

// These modules accept parsed JSON values. Like --jq-errors they only
// report known keys, array indexes and types, never the input values.
var reportValidators = map[string]string{
	"--python-errors": `"""Check a parsed JSON report with issues(value)."""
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
`,
}
