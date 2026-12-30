package mihomo

import (
	"maps"
	"slices"
)

type OutboundReferenceKind string

const (
	OutboundReferenceRule     OutboundReferenceKind = "rule"
	OutboundReferenceSubRule  OutboundReferenceKind = "sub-rule"
	OutboundReferenceMember   OutboundReferenceKind = "member"
	OutboundReferenceFallback OutboundReferenceKind = "fallback"
	OutboundReferenceDialer   OutboundReferenceKind = "dialer"
)

// OutboundReference describes one location in the effective configuration.
// Its rule text or definition name is private; show it only on demand.
type OutboundReference struct {
	Kind  OutboundReferenceKind
	Name  string // Referencing group, node, or named sub-rule list.
	Index int    // One-based position of the rule or group member.
	Rule  string // Exact effective rule text, if this is a rule reference.
}

func (v ConfigEditView) ReferencesToOutbound(name string) []OutboundReference {
	return v.outboundReferences[name]
}

func collectOutboundReferences(cfg map[string]any, view *ConfigEditView) {
	// A suppressed target can still have incoming references. Only surviving
	// rows can own a reference, but keep all editor rows as lookup targets.
	targets := make(map[string]struct{}, len(view.ProxyEditorRows)+len(view.GroupEditorRows))
	for _, rows := range [][]OutboundRow{view.ProxyEditorRows, view.GroupEditorRows} {
		for _, row := range rows {
			targets[row.Name] = struct{}{}
		}
	}
	if len(targets) == 0 {
		return
	}
	refs := make(map[string][]OutboundReference)
	add := func(target string, ref OutboundReference) {
		if _, ok := targets[target]; ok {
			refs[target] = append(refs[target], ref)
		}
	}
	addRule := func(rule string, ref OutboundReference) {
		kind, _, target := RuleFields(rule)
		if target == "" || kind == "SUB-RULE" {
			return // SUB-RULE links to a named rule list, not an outbound.
		}
		ref.Rule = rule
		add(target, ref)
	}
	for i, row := range view.Rules {
		addRule(row.Text, OutboundReference{Kind: OutboundReferenceRule, Index: i + 1})
	}
	subRules, _ := cfg["sub-rules"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(subRules)) {
		rows, _ := stringReferences(subRules, name)
		for i, rule := range rows {
			addRule(rule, OutboundReference{Kind: OutboundReferenceSubRule, Name: name, Index: i + 1})
		}
	}
	for _, group := range view.Groups {
		members, _ := stringReferences(group.Fields, "proxies")
		for i, member := range members {
			if member != group.Name {
				add(member, OutboundReference{Kind: OutboundReferenceMember, Name: group.Name, Index: i + 1})
			}
		}
		if fallback, _ := group.Fields["empty-fallback"].(string); fallback != "" && fallback != group.Name {
			add(fallback, OutboundReference{Kind: OutboundReferenceFallback, Name: group.Name})
		}
	}
	for _, node := range view.Proxies {
		if dialer, _ := node.Fields["dialer-proxy"].(string); dialer != "" && dialer != node.Name {
			add(dialer, OutboundReference{Kind: OutboundReferenceDialer, Name: node.Name})
		}
	}
	// Report literal inline declarations. Mihomo resolves provider filters
	// and dynamic members, so they do not extend the static validation graph.
	providers, _ := cfg["proxy-providers"].(map[string]any)
	for _, provider := range slices.Sorted(maps.Keys(providers)) {
		fields, _ := providers[provider].(map[string]any)
		if fields["type"] != "inline" {
			continue
		}
		payload, _ := fields["payload"].([]any)
		for _, item := range payload {
			node, _ := item.(map[string]any)
			name, _ := node["name"].(string)
			dialer, _ := node["dialer-proxy"].(string)
			if name == "" || dialer == "" {
				continue
			}
			// Check the target before allocating the provider-qualified name.
			if _, ok := targets[dialer]; ok {
				ref := OutboundReference{Kind: OutboundReferenceDialer, Name: provider + " / " + name}
				refs[dialer] = append(refs[dialer], ref)
			}
		}
	}
	view.outboundReferences = refs
}
