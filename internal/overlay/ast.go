package overlay

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	managedBeginRe = regexp.MustCompile(`^\s*#\s*>>>\s*mihomo-managed\s*\(([^)]+)\)\s*>>>\s*$`)
	managedEndRe   = regexp.MustCompile(`^\s*#\s*<<<\s*mihomo-managed\s*\(([^)]+)\)\s*<<<\s*$`)
)

// stripManagedBlocks removes balanced `# >>> mihomo-managed (tag) >>>` ...
// `# <<< mihomo-managed (tag) <<<` line ranges from raw YAML text, and drops
// unmatched marker lines without truncating trailing user configuration.
func stripManagedBlocks(raw []byte) []byte {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.Contains(text, "mihomo-managed") {
		return []byte(text)
	}
	lines := strings.Split(text, "\n")
	keep := make([]bool, len(lines))
	for i := range keep {
		keep[i] = true
	}

	for i := 0; i < len(lines); i++ {
		if !keep[i] {
			continue
		}
		mBegin := managedBeginRe.FindStringSubmatch(lines[i])
		if mBegin == nil {
			if managedEndRe.MatchString(lines[i]) {
				keep[i] = false
			}
			continue
		}
		tag := mBegin[1]
		endIdx := -1
		for j := i + 1; j < len(lines); j++ {
			if mEnd := managedEndRe.FindStringSubmatch(lines[j]); mEnd != nil && mEnd[1] == tag {
				endIdx = j
				break
			}
		}
		if endIdx == -1 {
			// Orphan marker line only; preserve everything after it.
			keep[i] = false
			continue
		}
		for k := i; k <= endIdx; k++ {
			keep[k] = false
		}
		i = endIdx
	}

	out := make([]string, 0, len(lines))
	for i, ln := range lines {
		if keep[i] {
			out = append(out, ln)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

func cleanManagedCommentStr(s string) string {
	if s == "" || !strings.Contains(s, "mihomo-managed") {
		return s
	}
	lines := strings.Split(s, "\n")
	kept := make([]string, 0, len(lines))
	for _, ln := range lines {
		if managedBeginRe.MatchString(ln) || managedEndRe.MatchString(ln) {
			continue
		}
		kept = append(kept, ln)
	}
	return strings.Join(kept, "\n")
}

func cleanManagedComments(n *yaml.Node) {
	if n == nil {
		return
	}
	n.HeadComment = cleanManagedCommentStr(n.HeadComment)
	n.LineComment = cleanManagedCommentStr(n.LineComment)
	n.FootComment = cleanManagedCommentStr(n.FootComment)
	for _, child := range n.Content {
		cleanManagedComments(child)
	}
}

func parseDocument(raw []byte) (*yaml.Node, *yaml.Node, error) {
	cleaned := stripManagedBlocks(raw)
	var doc yaml.Node
	if err := yaml.Unmarshal(cleaned, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse yaml: %w", err)
	}

	if doc.Kind == 0 {
		rootMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{rootMap}}, rootMap, nil
	}
	if doc.Kind != yaml.DocumentNode {
		return nil, nil, errors.New("unexpected yaml root kind")
	}
	if len(doc.Content) == 0 {
		rootMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Content = []*yaml.Node{rootMap}
		return &doc, rootMap, nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && (root.Tag == "!!null" || strings.TrimSpace(root.Value) == "") {
		root.Kind = yaml.MappingNode
		root.Tag = "!!map"
		root.Value = ""
		root.Style = 0
	}
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("expected top-level yaml mapping, got kind %d", root.Kind)
	}
	cleanManagedComments(&doc)
	return &doc, root, nil
}

func encodeDocument(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close yaml encoder: %w", err)
	}
	return buf.Bytes(), nil
}

func findMapValue(m *yaml.Node, key string) (*yaml.Node, *yaml.Node, int) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil, -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1], i
		}
	}
	return nil, nil, -1
}

func removeMapKey(m *yaml.Node, key string) bool {
	if m == nil || m.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}

func strNode(val string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val}
}

func setMapNode(m *yaml.Node, key string, val *yaml.Node) {
	_, existing, idx := findMapValue(m, key)
	if idx >= 0 {
		if existing != nil {
			if val.HeadComment == "" {
				val.HeadComment = existing.HeadComment
			}
			if val.LineComment == "" {
				val.LineComment = existing.LineComment
			}
			if val.FootComment == "" {
				val.FootComment = existing.FootComment
			}
		}
		m.Content[idx+1] = val
		return
	}
	m.Content = append(m.Content, strNode(key), val)
}

func setMapScalar(m *yaml.Node, key, tag, val string) {
	_, existing, idx := findMapValue(m, key)
	if idx >= 0 && existing != nil && existing.Kind == yaml.ScalarNode {
		existing.Tag = tag
		existing.Value = val
		existing.Style = 0
		return
	}
	setMapNode(m, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: val})
}

func setMapBool(m *yaml.Node, key string, v bool) {
	setMapScalar(m, key, "!!bool", strconv.FormatBool(v))
}

func setMapInt(m *yaml.Node, key string, v int) {
	setMapScalar(m, key, "!!int", strconv.Itoa(v))
}

func ensureMapNode(m *yaml.Node, key string) *yaml.Node {
	_, val, _ := findMapValue(m, key)
	if val != nil && val.Kind == yaml.MappingNode {
		val.Style = 0
		return val
	}
	created := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	setMapNode(m, key, created)
	return created
}

func ensureSeqNode(m *yaml.Node, key string) *yaml.Node {
	_, val, _ := findMapValue(m, key)
	if val != nil && val.Kind == yaml.SequenceNode {
		val.Style = 0
		return val
	}
	created := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	setMapNode(m, key, created)
	return created
}

func seqStrings(seq *yaml.Node) []string {
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]string, 0, len(seq.Content))
	for _, item := range seq.Content {
		if item.Kind == yaml.ScalarNode {
			out = append(out, item.Value)
		}
	}
	return out
}

func mapFieldStr(m *yaml.Node, key string) string {
	_, val, _ := findMapValue(m, key)
	if val != nil && val.Kind == yaml.ScalarNode {
		return val.Value
	}
	return ""
}

// parseMappingItems parses a YAML snippet containing either a single mapping
// (`{ name: ..., ... }`) or a YAML sequence (`- { name: ..., ... }`) into mapping nodes.
func parseMappingItems(snippet string) ([]*yaml.Node, error) {
	trimmed := strings.TrimSpace(snippet)
	if trimmed == "" {
		return nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, errors.New("empty yaml snippet")
	}
	top := doc.Content[0]
	switch top.Kind {
	case yaml.MappingNode:
		return []*yaml.Node{top}, nil
	case yaml.SequenceNode:
		out := make([]*yaml.Node, 0, len(top.Content))
		for _, item := range top.Content {
			if item.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("expected mapping item in sequence snippet, got kind %d", item.Kind)
			}
			out = append(out, item)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected mapping or sequence yaml snippet, got kind %d", top.Kind)
	}
}
