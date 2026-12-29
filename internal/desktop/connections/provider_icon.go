package connections

import (
	"errors"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// A selected file stays in the sheet until Save. Switching presets or
// cancelling the sheet discards both the bytes and their preview.
type providerIconDraft struct {
	icon, defaultIcon string
	data              []byte
	preview           ui.ImageSource
	open              bool
	query             string
	choices           []string
}

func newProviderIcon(p *provider.Provider) providerIconDraft {
	def := "generic"
	if preset := provider.Preset(p.Preset); preset != nil {
		def = widgets.Fallback(preset.Icon, def)
	}
	return providerIconDraft{icon: p.Icon, defaultIcon: def}
}

func (v *providerIconDraft) choose(icon string) {
	v.icon, v.data, v.preview = icon, nil, nil
	v.open, v.query = false, ""
}

func (v *providerIconDraft) apply(p *provider.Provider) error {
	id := v.icon
	if len(v.data) != 0 {
		var err error
		id, err = provider.StoreIcon(v.data)
		if err != nil {
			return err
		}
	} else if id == p.Icon {
		return nil
	}
	p.Icon, p.IconFrom = id, ""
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
				v.choose("")
				v.data, v.preview = data, img
			}
		})
	}()
}

func (d *Manager) providerIconField(c *ui.Context, sheet *core.Sheet, id string, v *providerIconDraft) {
	custom := v.preview != nil || strings.HasPrefix(v.icon, "file:")
	name, upload := strings.TrimSuffix(v.icon, "-color"), "上传图片"
	switch {
	case custom:
		name, upload = "自定义图片", "更换图片"
	case name == "" || v.icon == "generic":
		name = "默认图标"
	}
	widgets.Row(c, 52).Gap(8).Children(func() {
		if v.preview != nil {
			widgets.BrandImage(c, v.preview, 32)
		} else if id == "" && (v.icon == "" || v.icon == "generic") {
			ui.Box(c).Size(32, 32).Background(widgets.Soft).Radius(7).Center().Children(func() {
				widgets.Icon(c, "03-Providers", 18, widgets.Ink)
			})
		} else {
			widgets.Brand(c, id, v.icon, 32)
		}
		widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)).FontWeight(600)
		widgets.Segment(c, "内置图标", "内置图标", v.open, func() {
			v.open = !v.open
			if v.open && v.choices == nil {
				v.choices = magpieapi.ProviderIcons(provider.Presets())
			}
		})
		widgets.Tip(c, widgets.IconButton(c, "folder", upload, false, func() {
			d.chooseProviderImage(sheet, v)
		}), "PNG、JPEG、GIF、WebP、ICO 或 SVG，最大 1 MB")
		widgets.Button(c, "重置", false, func() {
			v.choose(v.defaultIcon)
			sheet.Issue = ""
		}).Disabled(v.preview == nil && (v.icon == "" || v.icon == v.defaultIcon))
	})
	if !v.open {
		return
	}
	widgets.SearchField(c, "搜索内置图标", &v.query, "按品牌名称搜索图标").Label("搜索内置图标")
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
	}).FillWidth().Height(float32(min(4, rows) * 38)).Shrink(0)
	widgets.Rule(c)
}
