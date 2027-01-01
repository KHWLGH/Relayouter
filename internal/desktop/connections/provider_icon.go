package connections

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Keep the picture and its provenance together, including when undoing a
// replacement with the same content-addressed file but a different URL.
type providerIconChoice struct {
	icon, from string
	data       []byte
	preview    ui.ImageSource
}

type providerIconDraft struct {
	providerIconChoice
	previous    *providerIconChoice
	defaultIcon string
	open        bool
	query       string
	choices     []string

	extract bool
	address string
	issue   error
	pending *providerIconJob
	fetch   providerIconFetch
	parent  context.Context
}

func newProviderIcon(p *provider.Provider) providerIconDraft {
	def := "generic"
	if preset := provider.Preset(p.Preset); preset != nil {
		def = widgets.Fallback(preset.Icon, def)
	}
	return providerIconDraft{
		providerIconChoice: providerIconChoice{icon: p.Icon, from: p.IconFrom},
		defaultIcon:        def, fetch: fetchProviderIcon,
	}
}

func (v *providerIconDraft) closePicker() {
	v.stopLookup()
	v.extract, v.address = false, ""
	v.parent = nil
	v.open, v.query = false, ""
}

func (v *providerIconDraft) replace(choice providerIconChoice) {
	old := v.providerIconChoice
	if old.icon != choice.icon || old.from != choice.from || len(old.data) != 0 || len(choice.data) != 0 {
		v.previous = &old
	}
	v.providerIconChoice = choice
}

func (v *providerIconDraft) choose(icon string) {
	v.closePicker()
	v.replace(providerIconChoice{icon: icon})
}

func (v *providerIconDraft) undo() {
	v.closePicker()
	if v.previous != nil {
		v.providerIconChoice, v.previous = *v.previous, nil
	}
}

func (v *providerIconDraft) apply(p *provider.Provider) error {
	if err := v.finishLookup(p); err != nil {
		return err
	}
	id, from := v.icon, v.from
	if len(v.data) != 0 {
		var err error
		id, err = provider.StoreIcon(v.data)
		if err != nil {
			return err
		}
		from = ""
	}
	p.Icon, p.IconFrom = id, from
	return nil
}

func readProviderImage(path string) ([]byte, ui.ImageSource, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, errors.New("无法打开所选图片")
	}
	defer file.Close()
	data, err := magpieapi.ReadIconImage(file)
	if err != nil {
		return nil, nil, err
	}
	img, err := widgets.DecodeBrand(data)
	return data, img, err
}

func (d *Manager) chooseProviderImage(sheet *core.Sheet, v *providerIconDraft) {
	if d.Win == nil || sheet.Working {
		return
	}
	v.stopLookup()
	sheet.Working, sheet.Issue = true, ""
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: d.Win, Title: "选择供应商图标",
			Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "ico", "svg"}}},
		})
		var data []byte
		var img ui.ImageSource
		if err == nil && len(paths) != 0 {
			data, img, err = readProviderImage(paths[0])
		}
		d.Win.Update(func() {
			if !d.Host.Showing(sheet) {
				return
			}
			sheet.Working = false
			if err != nil {
				sheet.Issue = core.ErrorText(err)
			} else if img != nil {
				v.closePicker()
				v.replace(providerIconChoice{data: data, preview: img})
			}
		})
	}()
}

func (d *Manager) providerIconField(c *ui.Context, sheet *core.Sheet, editor *providerEditor) {
	v := &editor.icon
	group := ui.Column(c.Key(v)).FillWidth().Shrink(0)
	editor.target.reveal(c, "供应商图标", group)
	ui.Local(group, "lookup", func() providerIconOwner {
		return providerIconOwner{sheet: sheet, draft: v}
	})
	editor.pollIcon()
	group.Children(func() {
		d.providerIconActions(c, sheet, editor)
		if v.extract {
			d.providerIconSourceField(c, sheet, editor)
		}
		if v.open {
			v.catalog(c, sheet)
		}
	})
}

func (d *Manager) providerIconActions(c *ui.Context, sheet *core.Sheet, editor *providerEditor) {
	v, id := &editor.icon, editor.id
	custom := v.preview != nil || strings.HasPrefix(v.icon, "file:")
	name, upload := strings.TrimSuffix(v.icon, "-color"), "上传图片"
	switch {
	case custom:
		name, upload = "自定义图片", "更换图片"
		if v.preview != nil && len(v.data) == 0 {
			name = "已提取图标"
		}
	case name == "" || v.icon == "generic":
		name = "默认图标"
	case editor.preset != nil && v.icon == v.defaultIcon:
		name = "预设图标"
	}
	widgets.Row(c, 48).Gap(6).Children(func() {
		if v.preview != nil {
			widgets.BrandImage(c, v.preview, 32)
		} else if id == "" && (v.icon == "" || v.icon == "generic") {
			ui.Box(c).Size(32, 32).Background(widgets.Soft).Radius(7).Center().Children(func() {
				widgets.Icon(c, "03-Providers", 18, widgets.Ink)
			})
		} else {
			widgets.Brand(c, id, v.icon, 32)
		}
		widgets.Flex(widgets.Label(c, name, 13, widgets.Ink)).FontWeight(600)
		widgets.Segment(c, "提取图标", "提取图标", v.extract, func() {
			v.stopLookup()
			v.open, v.extract = false, !v.extract
			if v.extract && v.address == "" && v.from != "" && editor.validIconURL(v.from) {
				v.address = v.from
			}
			sheet.Issue = ""
		})
		widgets.Segment(c, "内置图标", "内置图标", v.open, func() {
			v.stopLookup()
			v.open, v.extract = !v.open, false
			sheet.Issue = ""
			if v.open && v.choices == nil {
				v.choices = magpieapi.ProviderIcons(provider.Presets())
			}
		})
		widgets.Tip(c, widgets.IconButton(c, "folder", upload, false, func() {
			d.chooseProviderImage(sheet, v)
		}), "PNG、JPEG、GIF、WebP、ICO 或 SVG，最大 1 MB")
		if v.previous != nil {
			widgets.Button(c, "撤销", false, func() {
				v.undo()
				sheet.Issue = ""
			})
		}
		widgets.Button(c, "重置", false, func() {
			v.choose(v.defaultIcon)
			sheet.Issue = ""
		}).Disabled(!v.extract && v.preview == nil && (v.icon == "" || v.icon == v.defaultIcon))
	})
}

func (d *Manager) providerIconSourceField(c *ui.Context, sheet *core.Sheet, editor *providerEditor) {
	v := &editor.icon
	v.parent = d.Ctx
	window := c.Services()
	start := func() {
		sheet.Issue = ""
		editor.startIcon(d.Ctx, window)
	}
	preview := func() {
		if strings.TrimSpace(v.address) != "" && v.pending == nil {
			start()
		}
	}
	api, use := "从 API 提取", "预览"
	if v.issue != nil {
		if v.address == "" {
			api = "重试 API 提取"
		} else {
			use = "重试"
		}
	} else if v.address != "" && v.address == v.from {
		use = "重新提取"
	}
	widgets.Row(c, 40).Gap(6).Children(func() {
		widgets.Tip(c, widgets.Button(c, api, false, func() {
			v.address = ""
			start()
		}).Disabled(v.pending != nil), "从当前 API 地址查找网站图标，仅使用公网主机名和端口")
		input := widgets.Flex(widgets.SearchField(c, "图标网址", &v.address, "网站或图片地址，如 example.com"))
		input.Label(i18n.T("网站或图片地址")).OnSubmit(preview).OnChange(func() {
			v.stopLookup()
			sheet.Issue = ""
		})
		if editor.privateIconAddress(v.address) {
			input.Password().AccessHidden(true)
		}
		if v.pending != nil {
			widgets.Button(c, "取消提取", false, v.closePicker)
		} else {
			widgets.Button(c, use, true, preview).Disabled(strings.TrimSpace(v.address) == "")
		}
		if v.issue != nil {
			widgets.Button(c, "放弃提取", false, func() {
				v.closePicker()
				sheet.Issue = ""
			})
		}
	})
	if v.issue != nil && sheet.Issue == "" {
		widgets.Paragraph(c, v.issue.Error())
	} else if v.pending != nil {
		widgets.Label(c, "正在提取图标…", 13, widgets.Body)
	}
}

func (v *providerIconDraft) catalog(c *ui.Context, sheet *core.Sheet) {
	widgets.SearchField(c, "搜索内置图标", &v.query, "按品牌名称搜索图标").Label(i18n.T("搜索内置图标"))
	var matches []string
	for _, icon := range v.choices {
		if widgets.Matches(v.query, icon) {
			matches = append(matches, icon)
		}
	}
	if len(matches) == 0 {
		widgets.Empty(c, "没有匹配的图标")
		return
	}
	const columns = 4
	rows := (len(matches) + columns - 1) / columns
	ui.List(c.Key("图标 "+v.query), nil, rows, func(i int) {
		widgets.Row(c, 38).Gap(4).Children(func() {
			for col := range columns {
				index := i*columns + col
				if index >= len(matches) {
					widgets.Flex(ui.Box(c))
					continue
				}
				icon := matches[index]
				title := strings.TrimSuffix(icon, "-color")
				button := widgets.Flex(widgets.Action(c, "选择图标 "+icon, func() {
					v.choose(icon)
					sheet.Issue = ""
				})).Height(34).PaddingX(5).Gap(5)
				if icon == v.icon {
					button.Background(widgets.Shade).Border(1, widgets.Ink)
				}
				widgets.Tip(c, button, title).Children(func() {
					widgets.Brand(c, icon, icon, 23)
					widgets.Flex(widgets.Label(c, title, 12, widgets.Ink))
				})
			}
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(float32(min(4, rows) * 38)).Shrink(0)
	widgets.Rule(c)
}
