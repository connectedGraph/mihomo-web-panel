package overlay

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	ErrNoSelectGroup     = errors.New("no select proxy group found in proxy-groups")
	ErrTargetGroupMissed = errors.New("configured target_group not found in proxy-groups")
)

var preferredGroupNames = []string{
	"SELECT",
	"Proxy",
	"节点选择",
	"手动切换",
	"🚀 节点选择",
	"🔰 选择节点",
}

// ResolveTargetGroup locates the primary select proxy-group in the subscription AST.
// Resolution order:
// 1. Explicit configured name (must exist in proxy-groups if non-empty).
// 2. Well-known select group names (case-insensitive).
// 3. First type == "select" group containing at least one non-DIRECT/REJECT member.
func ResolveTargetGroup(root *yaml.Node, configured string) (string, error) {
	_, groupsSeq, _ := findMapValue(root, "proxy-groups")
	if groupsSeq == nil || groupsSeq.Kind != yaml.SequenceNode || len(groupsSeq.Content) == 0 {
		if strings.TrimSpace(configured) != "" {
			return "", fmt.Errorf("%w: %q", ErrTargetGroupMissed, configured)
		}
		return "", ErrNoSelectGroup
	}

	type candidate struct {
		name      string
		groupType string
		members   []string
		hasUse    bool
	}
	var selectGroups []candidate
	allNames := map[string]string{} // lowercase trimmed -> exact name

	for _, item := range groupsSeq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		name := strings.TrimSpace(mapFieldStr(item, "name"))
		gtype := strings.TrimSpace(mapFieldStr(item, "type"))
		if name == "" {
			continue
		}
		allNames[strings.ToLower(name)] = name
		if strings.EqualFold(gtype, "select") {
			_, proxiesVal, _ := findMapValue(item, "proxies")
			_, useVal, _ := findMapValue(item, "use")
			selectGroups = append(selectGroups, candidate{
				name:      name,
				groupType: gtype,
				members:   seqStrings(proxiesVal),
				hasUse:    len(seqStrings(useVal)) > 0,
			})
		}
	}

	if want := strings.TrimSpace(configured); want != "" {
		// Exact match first, then case-insensitive trimmed match.
		for _, g := range selectGroups {
			if g.name == want {
				return g.name, nil
			}
		}
		if exact, ok := allNames[strings.ToLower(want)]; ok {
			return exact, nil
		}
		return "", fmt.Errorf("%w: %q", ErrTargetGroupMissed, want)
	}

	if len(selectGroups) == 0 {
		return "", ErrNoSelectGroup
	}

	for _, wellKnown := range preferredGroupNames {
		for _, g := range selectGroups {
			if strings.EqualFold(g.name, wellKnown) {
				return g.name, nil
			}
		}
	}

	for _, g := range selectGroups {
		if g.hasUse {
			return g.name, nil
		}
		for _, member := range g.members {
			upper := strings.ToUpper(strings.TrimSpace(member))
			if upper != "" && upper != "DIRECT" && upper != "REJECT" {
				return g.name, nil
			}
		}
	}

	return "", ErrNoSelectGroup
}

func findGroupNode(root *yaml.Node, groupName string) *yaml.Node {
	_, groupsSeq, _ := findMapValue(root, "proxy-groups")
	if groupsSeq == nil || groupsSeq.Kind != yaml.SequenceNode {
		return nil
	}
	for _, item := range groupsSeq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(mapFieldStr(item, "name")), strings.TrimSpace(groupName)) {
			return item
		}
	}
	return nil
}

func addMemberToGroup(root *yaml.Node, groupName, member string) {
	grp := findGroupNode(root, groupName)
	if grp == nil {
		return
	}
	proxiesSeq := ensureSeqNode(grp, "proxies")
	for _, existing := range seqStrings(proxiesSeq) {
		if existing == member {
			return
		}
	}
	proxiesSeq.Content = append(proxiesSeq.Content, strNode(member))
}

func removeMemberFromGroup(root *yaml.Node, groupName, member string) {
	grp := findGroupNode(root, groupName)
	if grp == nil {
		return
	}
	_, proxiesSeq, _ := findMapValue(grp, "proxies")
	if proxiesSeq == nil || proxiesSeq.Kind != yaml.SequenceNode {
		return
	}
	kept := make([]*yaml.Node, 0, len(proxiesSeq.Content))
	for _, n := range proxiesSeq.Content {
		if n.Kind == yaml.ScalarNode && n.Value == member {
			continue
		}
		kept = append(kept, n)
	}
	proxiesSeq.Content = kept
}

func reorderGroupMembers(root *yaml.Node, groupName string, preferred []string) {
	if len(preferred) == 0 {
		return
	}
	grp := findGroupNode(root, groupName)
	if grp == nil {
		return
	}
	_, proxiesSeq, _ := findMapValue(grp, "proxies")
	if proxiesSeq == nil || proxiesSeq.Kind != yaml.SequenceNode || len(proxiesSeq.Content) == 0 {
		return
	}

	used := make([]bool, len(proxiesSeq.Content))
	reordered := make([]*yaml.Node, 0, len(proxiesSeq.Content))

	for _, want := range preferred {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		for i, node := range proxiesSeq.Content {
			if !used[i] && node.Kind == yaml.ScalarNode && node.Value == want {
				used[i] = true
				reordered = append(reordered, node)
				break
			}
		}
	}
	for i, node := range proxiesSeq.Content {
		if !used[i] {
			reordered = append(reordered, node)
		}
	}
	proxiesSeq.Content = reordered
}
