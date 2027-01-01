package resources

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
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

func (details marketDetails) load(runtime *core.Runtime, key string, read func(context.Context) marketDetail) marketDetail {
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
			value := read(ctx)
			return &value, ctx.Err()
		})
	}
	return marketDetail{}
}

func (item marketEntry) iconURL() string {
	if item.skill != nil {
		return item.skill.Icon
	}
	if item.server != nil {
		return item.server.Icon
	}
	return ""
}

func (page *marketResults) iconChoice(c *ui.Context, details marketDetails) {
	if !page.hasAvatars {
		return
	}
	widgets.SwitchRow(c, "仅为本次结果从 GitHub 补全头像", page.remoteIcons, false, func(on bool) {
		page.remoteIcons = on
		// Retry local misses on opt-in and cancel outstanding downloads on opt-out.
		for key, data := range details {
			if strings.HasPrefix(key, "icon:") && (data.Data == nil || data.Data.icon == nil) {
				core.DiscardData(data)
				delete(details, key)
			}
		}
	})
	widgets.Label(c, "默认使用本地图标。开启后，GitHub 可看到作者账号和你的 IP 地址。", 12, widgets.Body).MarginY(4)
}

func (details marketDetails) populate(runtime *core.Runtime, item *marketEntry, remote bool) ui.ImageSource {
	if s := item.skill; s != nil {
		if id := s.ID; s.Description == "" && id != "" {
			detail := details.load(runtime, "about:"+id, func(context.Context) marketDetail {
				return marketDetail{description: bundleText(library.SkillsAbout([]string{id})[id])}
			})
			if detail.description != "" {
				copy := *s
				copy.Description = detail.description
				item.skill = &copy
			}
		}
	}
	icon := item.iconURL()
	if icon == "" || len(icon) > 4096 {
		return nil
	}
	return details.load(runtime, "icon:"+icon, func(ctx context.Context) marketDetail {
		if remote {
			return marketDetail{icon: loadMarketIcon(ctx, icon, gateway.PublicClient().Transport)}
		}
		return marketDetail{icon: loadMarketIcon(ctx, icon, nil)}
	}).icon
}

func (item marketEntry) row(c *ui.Context, kind string, icon ui.ImageSource, open func()) {
	item.translatedRow(c, kind, icon, translations{}, open)
}

func (item marketEntry) translatedRow(c *ui.Context, kind string, icon ui.ImageSource, texts translations, open func()) {
	note := item.note
	if item.have != "" {
		note = "已安装  " + note
	}
	description := texts.show(item.about())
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
				widgets.RawTip(c, widgets.RawLabel(c, item.title, 15, widgets.Ink).FontWeight(600), item.title)
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
				if showDescription {
					widgets.RawTip(c, widgets.RawLabel(c, description, 13, widgets.Body).Height(17), description)
				}
			})
			widgets.Icon(c, "next", 16, widgets.Body)
		})
		widgets.Rule(c)
	})
}
