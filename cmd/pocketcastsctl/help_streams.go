package main

// Keep only the traversal structure. A nil leaf treats a free-form map
// or a list of strings as one field, without exposing its contents.
func (s *reportSchema) shape() any {
	if s.Items != nil {
		return []any{s.Items.shape()}
	}
	if len(s.Properties) == 0 {
		return nil
	}
	fields := make(map[string]any, len(s.Properties))
	for key, child := range s.Properties {
		fields[key] = child.shape()
	}
	return fields
}

// Both filters own the input stream. Use only guide keys and numeric
// indexes in paths, even when the report has an unexpected shape.
const streamStart = `# Run with jq -n -f
if . != null then error("run this filter with jq -n -f") else . end |
%s as $shape |
`

var reportStreams = map[string]string{
	"--jq-diff": `def changes($s; $path; $a; $b):
  if ($s | type) == "object" and ($a | type) == "object" and ($b | type) == "object" then
    ($s | keys[]) as $key |
    ($path + [$key]) as $p |
    if ($a | has($key)) then
      if ($b | has($key)) then changes($s[$key]; $p; $a[$key]; $b[$key])
      else {path: $p, change: "removed"} end
    elif ($b | has($key)) then {path: $p, change: "added"}
    else empty end
  elif ($s | type) == "array" and ($a | type) == "array" and ($b | type) == "array" then
    ($a | length) as $m | ($b | length) as $n |
    range(0; ([$m, $n] | max)) as $i |
    ($path + [$i]) as $p |
    if $i >= $m then {path: $p, change: "added"}
    elif $i >= $n then {path: $p, change: "removed"}
    else changes($s[0]; $p; $a[$i]; $b[$i]) end
  elif $a != $b then {path: $path, change: "changed"}
  else empty end;
` + streamStart + `[limit(3; inputs)] |
if length != 2 then error("expected exactly two JSON values")
else [changes($shape; []; .[0]; .[1])] end
`,
	"--jq-profile": `def observations($s; $path):
  [$path, type],
  (if ($s | type) == "object" and type == "object" then
     ($s | keys[]) as $key |
     ($path + (if $path == "." then "" else "." end) + $key) as $p |
     if has($key) then .[$key] | observations($s[$key]; $p)
     else [$p, "missing"] end
   elif ($s | type) == "array" and type == "array" then
     .[] | observations($s[0]; $path + "[]")
   else empty end);
` + streamStart + `reduce (inputs | observations($shape; ".")) as $o
  ({}; .[$o[0]][$o[1]] += 1)
`,
}
