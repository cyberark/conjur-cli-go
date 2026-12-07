// pkg/output/yaml.go
package output

import (
	"encoding/json"
	"io"

	"gopkg.in/yaml.v3"
)

// renderYAML writes data as YAML with the same field names, omissions and
// order as --output json. yaml.v3 knows nothing of json tags, so encoding a
// typed API struct directly would emit lowercased Go field names
// ("authndescriptors") and every omitempty field. Going through the JSON
// encoding instead, parsed as YAML (JSON is a subset), keeps the json tags'
// names and the struct's field order.
func renderYAML(w io.Writer, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(encoded, &doc); err != nil {
		return err
	}
	clearYAMLStyle(&doc)

	enc := yaml.NewEncoder(w)
	if err := enc.Encode(&doc); err != nil {
		enc.Close()
		return err
	}
	return enc.Close()
}

// clearYAMLStyle drops the flow ({...}, [...]) and double-quoted styles the
// JSON input left on every node, so the output is block-style YAML. Each
// scalar keeps its resolved tag, so a string that would read back as
// another type ("123", "true") is still quoted.
func clearYAMLStyle(n *yaml.Node) {
	n.Style = 0
	for _, c := range n.Content {
		clearYAMLStyle(c)
	}
}
