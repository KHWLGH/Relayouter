// Package modelchoices collects the models Magpie can use for a particular
// job. Read these catalogs on a background worker inside provider.Hold.
package modelchoices

import (
	"cmp"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Option respects custom model labels and the provider's display name.
func Option(s *settings.Settings, ref, name, source string) widgets.NamedValue {
	label := provider.ShownName(s, ref, cmp.Or(s.ModelNames[ref], name, ref))
	if source != "" && label != ref {
		label += "（" + source + "）"
	}
	return widgets.NamedValue{Value: ref, Name: label}
}

// ImageModelOptions also includes image-only groups, which are absent from
// the chat catalog. A hidden model can still be the current choice.
func ImageModelOptions(s settings.Settings) []widgets.NamedValue {
	var out []widgets.NamedValue
	byProvider := map[string]map[string]bool{}
	disabled := provider.DisabledPattern()
	image, codex := gateway.ListedDrawer(s.ImageGen), gateway.ListedDrawer(s.CodexImages)
	for _, p := range provider.All() {
		if !p.On() || p.DecideOnly() {
			continue
		}
		models := gateway.Drawers(p)
		if len(models) == 0 {
			continue
		}
		set := make(map[string]bool, len(models))
		byProvider[p.ID] = set
		for _, m := range catalog.NewestFirst(models) {
			set[m.ID] = true
			ref := p.ID + "/" + m.ID
			if ref != image && ref != codex && (p.DrawerHidden(m.ID) || disabled(p.ID, m.ID) != "") {
				continue
			}
			source := p.Shown()
			if gateway.VendorPicksDrawer(p) {
				source += "（由平台选择版本）"
			}
			out = append(out, Option(&s, ref, cmp.Or(m.Name, m.ID), source))
		}
	}
	if len(byProvider) > 0 {
		draws := gateway.GroupDrawsIn(byProvider)
		for _, g := range provider.Groups() {
			if ref := g.Ref(); !g.Disabled && !g.Hidden && draws(ref) {
				out = append(out, Option(&s, ref, cmp.Or(g.Name, g.ID), "路由组"))
			}
		}
	}
	return out
}

// AutoTextModel matches Magpie's automatic choice for market translation
// and routing group drafts. Fail closed if the memory preferences are unreadable.
func AutoTextModel(s settings.Settings) (string, error) {
	memory, err := memdistill.Load()
	if err != nil {
		return "", err
	}
	if memory.Model != "" && (memory.On || memory.Dream) {
		if _, _, ok := provider.Resolve(memory.Model); ok {
			return memory.Model, nil
		}
	}
	if s.Vision != "" && s.Vision != "off" {
		if _, _, ok := provider.Resolve(s.Vision); ok {
			return s.Vision, nil
		}
	}
	return gateway.AutoVision(), nil
}
