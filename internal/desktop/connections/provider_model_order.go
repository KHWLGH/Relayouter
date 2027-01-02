package connections

import (
	"cmp"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Presentation metadata is calculated on the catalog worker. Sorting the
// actual vendor list would change implicit picks, first-model tests and saves.
type modelPresentation struct {
	rank                     int
	released, local, server  string
	route, duplicate, images bool
	keys                     int
}

func (p ProviderInfo) chipLabel(m widgets.Item) string {
	if edit, ok := p.preferences[m.ID]; ok && edit.before.name != edit.after.name {
		return cmp.Or(edit.after.name, p.catalogNames[m.ID], m.ID)
	}
	if (m.Name == "" || m.Name == m.ID) && p.catalogNames[m.ID] != "" {
		return p.catalogNames[m.ID]
	}
	return cmp.Or(m.Name, m.ID)
}

func (p ProviderInfo) presentation(ms []catalog.Model) map[string]modelPresentation {
	meta := make(map[string]modelPresentation, len(ms))
	for _, m := range ms {
		day := m.Released
		if day == "" {
			day = catalog.ReleasedOf(m.ID)
		}
		images := m.Images || catalog.SeesImages(m.ID)
		if m.ImageInput != nil {
			images = *m.ImageInput
		}
		meta[m.ID] = modelPresentation{images: images, released: day, local: m.Local, server: cmp.Or(m.ByShown, m.By, m.Local), route: m.RoutingGroup(), keys: len(m.Keys)}
	}
	type row struct {
		id, name string
		version  catalog.Family
		meta     modelPresentation
		group    int
	}
	items := make([]row, 0, len(p.AllModels))
	counts := make(map[string]int)
	unknown := modelMakerRank("")
	var many bool
	for _, m := range p.AllModels {
		info, listed := meta[m.ID]
		if !listed {
			info.images = catalog.SeesImages(m.ID)
		}
		a := row{id: m.ID, name: p.chipLabel(m), meta: info, group: modelMakerRank(p.makers[m.ID])}
		switch {
		case a.meta.route:
			a.group = -2
		case a.meta.local != "":
			a.group = -1
		case a.group != unknown:
			a.version = modelVersion(a.name, a.id)
		}
		if len(items) > 0 && a.group != items[0].group {
			many = true
		}
		counts[strings.ToLower(a.name)]++
		items = append(items, a)
	}
	var byName func(string, string) int
	slices.SortStableFunc(items, func(a, b row) int {
		if a.group != b.group {
			return cmp.Compare(a.group, b.group)
		}
		if a.group == -2 {
			return 0
		}
		if a.group == -1 && a.meta.server != b.meta.server {
			return strings.Compare(a.meta.server, b.meta.server)
		}
		if a.group == unknown && many {
			if byName == nil {
				byName = modelNameOrder()
			}
			return byName(a.name, b.name)
		}
		if a.meta.released != b.meta.released {
			return strings.Compare(b.meta.released, a.meta.released)
		}
		return compareModelVersion(a.version, b.version)
	})
	for i, a := range items {
		a.meta.rank = i + 1
		a.meta.duplicate = counts[strings.ToLower(a.name)] > 1
		meta[a.id] = a.meta
	}
	return meta
}
