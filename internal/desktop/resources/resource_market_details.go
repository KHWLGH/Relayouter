package resources

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type marketDetail struct {
	description string
	icon        ui.ImageSource
}

// The virtual list asks only for rows it builds. Share an icon between
// rows from the same publisher and retire pending callbacks on search.
type marketDetails map[string]*core.Dataset[marketDetail]

func (details marketDetails) discard() {
	for _, data := range details {
		core.DiscardData(data)
	}
	clear(details)
}

func (details marketDetails) load(runtime *core.Runtime, key string, read func() marketDetail) marketDetail {
	if data := details[key]; data != nil {
		if data.Data != nil {
			return *data.Data
		}
		return marketDetail{}
	}
	busy := 0
	for _, data := range details {
		if data.Busy {
			busy++
		}
	}
	if busy < 6 {
		data := &core.Dataset[marketDetail]{}
		details[key] = data
		core.LoadData(runtime, data, false, func(ctx context.Context) (*marketDetail, error) {
			value := read()
			return &value, ctx.Err()
		})
	}
	return marketDetail{}
}

func (details *marketDetails) populate(runtime *core.Runtime, item *marketEntry) ui.ImageSource {
	if *details == nil {
		*details = make(marketDetails)
	}
	var icon string
	if s := item.skill; s != nil {
		icon = s.Icon
		if id := s.ID; s.Description == "" && id != "" {
			detail := details.load(runtime, "about:"+id, func() marketDetail {
				return marketDetail{description: bundleText(library.SkillsAbout([]string{id})[id])}
			})
			if detail.description != "" {
				copy := *s
				copy.Description = detail.description
				item.skill = &copy
			}
		}
	} else if item.server != nil {
		icon = item.server.Icon
	}
	if icon == "" {
		return nil
	}
	return details.load(runtime, "icon:"+icon, func() marketDetail {
		data, _, err := library.Icon(icon)
		if err != nil {
			return marketDetail{}
		}
		image, _ := widgets.DecodeBrand(data)
		return marketDetail{icon: image}
	}).icon
}

func (item marketEntry) row(c *ui.Context, kind string, icon ui.ImageSource, open func()) {
	note := item.note
	if item.have != "" {
		note = "已安装  " + note
	}
	description := ""
	if item.skill != nil {
		description = item.skill.Description
	} else if item.server != nil {
		description = item.server.Description
	}
	description = bundleText(strings.Join(strings.Fields(description), " "))
	ui.Column(c).FillWidth().Children(func() {
		// The pointer can already be over the next entry when the market
		// finishes loading a description or an icon.
		showDescription := description != "" || item.skill != nil && item.skill.ID != ""
		height := float32(56)
		if showDescription {
			height = 76
		}
		widgets.Action(c, item.title, open).FillWidth().Height(height).PaddingX(9).Gap(10).Children(func() {
			if icon != nil {
				widgets.BrandImage(c, icon, 26)
			} else {
				widgets.Icon(c, kind, 26, widgets.Body)
			}
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, item.title, 15, widgets.Ink).FontWeight(600), item.title)
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
				if showDescription {
					widgets.Tip(c, widgets.Label(c, description, 13, widgets.Body).Height(17), description)
				}
			})
			widgets.Icon(c, "next", 16, widgets.Body)
		})
		widgets.Rule(c)
	})
}
