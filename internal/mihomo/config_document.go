package mihomo

import (
	"bytes"
	"io"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// A document is private to a single build or edit. Apply all changes to its
// fields before serializing, including the instance's listener and TUN policy.
type configDocument map[string]any

// ConfigDiffFields exposes the builder's normalized values, including
// ordered policies, without applying any additional instance settings.
func ConfigDiffFields(raw []byte) (map[string]any, error) {
	return decodeConfig(raw)
}

func decodeConfig(raw []byte) (configDocument, error) {
	cfg, _, err := decodeConfigWithNode(raw)
	return cfg, err
}

func decodeConfigWithNode(raw []byte) (configDocument, *yaml.Node, error) {
	if len(raw) > MaxConfigSize || len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, configSizeError()
	}
	var doc yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&doc); err != nil {
		return nil, nil, invalidConfigMapping()
	}
	cfg, err := configFields(&doc)
	if err != nil || cfg == nil {
		return nil, nil, invalidConfigMapping()
	}
	if err := d.Decode(&yaml.Node{}); err != io.EOF {
		return nil, nil, diag.New("diagnostic.config.yamlDocuments", "invalid Mihomo YAML: multiple documents are not supported")
	}
	return cfg, &doc, nil
}

func configSizeError() error {
	return diag.New("diagnostic.config.yamlSize", "Mihomo YAML must be nonempty and at most 8 MiB")
}

func invalidConfigMapping() error {
	return diag.New("diagnostic.config.yamlMapping", "invalid Mihomo YAML: expected one mapping with unique keys")
}

// yaml.v3 chooses the map type from key tags before decoding the keys.
// An explicit !!binary key, for example, can still decode to a string.
func stringMapping(value any) map[string]any {
	switch fields := value.(type) {
	case map[string]any:
		return fields
	case map[any]any:
		converted := make(map[string]any, len(fields))
		for key, value := range fields {
			name, ok := key.(string)
			if !ok {
				return nil
			}
			converted[name] = value
		}
		return converted
	}
	return nil
}

func (cfg configDocument) encode() ([]byte, error) {
	out, err := encodeConfigYAML(cfg)
	if err != nil {
		return out, err
	}
	doc, ok := checkEncodedYAML(out, needsKeyCheck(map[string]any(cfg)))
	if !ok {
		return nil, invalidConfigMapping()
	}
	if doc != nil {
		return encodeConfigYAML(doc)
	}
	return out, nil
}

// Patch only edited form fields. Leave other nodes, including comments and
// ordering, intact when returning to a YAML draft.
func patchConfigFields(section *yaml.Node, fields map[string]any, changed []string) error {
	for _, key := range changed {
		i := 0
		for i < len(section.Content) && section.Content[i].Value != key {
			i += 2
		}
		v, ok := fields[key]
		if !ok {
			if i < len(section.Content) {
				section.Content = slices.Delete(section.Content, i, i+2)
			}
			continue
		}
		var value yaml.Node
		if err := value.Encode(v); err != nil {
			return diag.New("diagnostic.config.encode", "cannot encode Mihomo YAML")
		}
		if i == len(section.Content) {
			section.Content = append(section.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &value)
		} else {
			old := section.Content[i+1]
			value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
			section.Content[i+1] = &value
		}
	}
	return nil
}

// Only inspect generated YAML: the decoder has already expanded real merges.
// yaml.v3 can emit the literal string "<<" as a merge token. Inspect syntax
// before decoding any values, and re-encode only if a scalar needed quoting.
func checkEncodedYAML(raw []byte, checkKeys bool) (*yaml.Node, bool) {
	if !checkKeys && !bytes.Contains(raw, []byte("<<")) {
		return nil, true
	}
	var doc yaml.Node
	quoted := false
	if yaml.Unmarshal(raw, &doc) != nil || !checkEncodedNode(&doc, &quoted) {
		return nil, false
	}
	if !quoted {
		return nil, true
	}
	return &doc, true
}

// Stop the encoder as soon as merged fields or expanded aliases exceed the
// output limit. The YAML encoder wraps writer errors, so record the cause.
type configBuffer struct {
	bytes.Buffer
	overflow bool
}

func (out *configBuffer) Write(p []byte) (int, error) {
	if len(p) > MaxConfigSize-out.Len() {
		out.overflow = true
		return 0, io.ErrShortWrite
	}
	return out.Buffer.Write(p)
}

func encodeConfigYAML(value any) ([]byte, error) {
	var out configBuffer
	enc := yaml.NewEncoder(&out)
	if enc.Encode(value) != nil || enc.Close() != nil {
		if out.overflow {
			return nil, configSizeError()
		}
		return nil, diag.New("diagnostic.config.encode", "cannot encode Mihomo YAML")
	}
	return out.Bytes(), nil
}

func needsKeyCheck(value any) bool {
	switch v := value.(type) {
	case map[any]any:
		return true
	case map[string]any:
		for _, child := range v {
			if needsKeyCheck(child) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if needsKeyCheck(item) {
				return true
			}
		}
	case dnsPolicy:
		for _, entry := range v {
			if needsKeyCheck(entry.value) {
				return true
			}
		}
	}
	return false
}

func checkEncodedNode(n *yaml.Node, quoted *bool) bool {
	if n.Kind == yaml.ScalarNode && n.Value == "<<" && n.ShortTag() == "!!merge" {
		n.Tag, n.Style = "!!str", yaml.DoubleQuotedStyle
		*quoted = true
	}
	if n.Kind == yaml.MappingNode {
		keys := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if keys[key.Value] {
				return false
			}
			keys[key.Value] = true
		}
	}
	for _, child := range n.Content {
		if !checkEncodedNode(child, quoted) {
			return false
		}
	}
	return true
}
