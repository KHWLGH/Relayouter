package preferences

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Both management endpoints report the active model as well as any
// separate download in progress. Loading the settings list alone should
// not start Windows OCR or enumerate model devices.
type readerState struct {
	pii.Status
	On, Chosen             bool
	Models                 []pii.Status
	Reader, System         string
	MinScore, DefaultScore float64
}

type maskReaders struct {
	text, image readerState
	checked     time.Time
}

func readMaskReaders(ctx context.Context) (*maskReaders, error) {
	if _, err := settings.LoadChecked(); err != nil {
		return nil, err
	}
	var v maskReaders
	if err := magpieapi.Local.Call(ctx, "privacy-model", nil, nil, &v.text); err != nil {
		return nil, err
	}
	if err := magpieapi.Local.Call(ctx, "image-reader", nil, nil, &v.image); err != nil {
		return nil, err
	}
	v.checked = time.Now()
	return &v, nil
}

func (d *Editor) LoadMaskReaders() {
	core.LoadData(d.Runtime, &d.maskReaders, true, readMaskReaders)
}

func readerName(s pii.Status) string {
	switch s.Model {
	case pii.AstrLinkGuard:
		return "AstrLink Guard"
	case pii.PrivacyFilter:
		return "Privacy Filter"
	}
	return widgets.Fallback(s.Name, s.Model)
}

func readerSize(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
}

func readerProgress(s pii.Status) string {
	if s.Total > 0 {
		return i18n.F("正在下载 %.0f%%", float64(s.Done)*100/float64(s.Total))
	}
	return "正在下载"
}

func (v *maskReaders) summary(image bool) string {
	if image {
		if v.image.Downloading {
			return readerProgress(v.image.Status)
		}
		return widgets.Fallback(v.image.Reader, "暂无可用的文字识别引擎")
	}
	for _, model := range v.text.Models {
		if model.Downloading {
			return readerName(model) + "  " + readerProgress(model)
		}
	}
	if !v.text.On {
		return "已关闭"
	}
	name := readerName(v.text.Status)
	if !v.text.Installed {
		if v.text.Supported && v.text.ManagedWeights {
			return name + "（按需下载）"
		}
		return name + "（不可用）"
	}
	return name
}

func (d *Editor) maskReaderLink(c *ui.Context, image bool) {
	label := "本机脱敏模型"
	if image {
		label = "图片文字识别"
	}
	note := "查看与选择"
	if d.maskReaders.Issue != "" {
		note = "读取失败，点击重试"
	} else if v := d.maskReaders.Data; v != nil {
		note = v.summary(image)
		if !image && !d.maskReaders.Busy && !d.Saving && (v.image.Downloading || slices.ContainsFunc(v.text.Models, func(s pii.Status) bool { return s.Downloading })) {
			if wait := time.Second - c.Now().Sub(v.checked); wait > 0 {
				c.After(wait)
			} else {
				d.LoadMaskReaders()
			}
		}
	}
	widgets.LinkRow(c, label, note, func() {
		if d.maskReaders.Issue != "" || d.maskReaders.Data == nil {
			d.LoadMaskReaders()
		}
		d.Host.PromptSheet(&core.Sheet{Title: label, Body: func(c *ui.Context) {
			core.ShowData(d.LoadMaskReaders, c, &d.maskReaders, func(c *ui.Context, v *maskReaders) {
				d.maskReaderEditor(c, v, image)
			})
		}})
	})
}

func (d *Editor) maskReaderEditor(c *ui.Context, v *maskReaders, image bool) {
	path := "privacy-model"
	state := v.text
	if image {
		path, state = "image-reader", v.image
		widgets.KeyValue(c, "当前识别引擎", v.summary(true))
		widgets.KeyValue(c, "系统识别", widgets.Fallback(state.System, "不可用"))
		if state.Reader == "" {
			widgets.Paragraph(c, "当前无法识别图片中的文字。严格模式会拦截无法识别的图片，否则按原图发送。")
		}
	} else {
		widgets.KeyValue(c, "当前模型", v.summary(false))
		if state.On && !state.Chosen {
			widgets.Paragraph(c, "使用默认模型。开启密钥或个人信息脱敏后，网关可按需下载。")
		}
	}
	busy := d.Saving || d.maskReaders.Busy || d.maskReaders.Issue != ""
	change := func(action, model string, score float64) {
		input := map[string]any{"do": action, "model": model, "score": score}
		d.Host.ChangeAfter("已更新识别设置", func() error {
			if _, err := settings.LoadChecked(); err != nil {
				return err
			}
			return magpieapi.Local.Call(d.Ctx, path, nil, input, nil)
		}, nil)
	}
	for _, model := range state.Models {
		current := state.On && state.Model == model.Model
		title, action := "启用", "on"
		note := "已安装"
		switch {
		case model.Downloading:
			title, action = "取消下载", "cancel"
			note = readerProgress(model)
		case !model.Supported || !model.Installed && !model.ManagedWeights:
			title, action, note = "不可用", "", "请检查系统和插件状态"
		case !model.Installed:
			title = "下载并启用"
			note = readerSize(model.Size)
		case current:
			title, action, note = "已启用", "", "正在使用"
		}
		if model.Running {
			note = widgets.Fallback(model.Device, "运行中")
		}
		widgets.Row(c.Key(model.Model), 56).Gap(8).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Label(c, readerName(model), 14, widgets.Ink)
				widgets.Label(c, note, 13, widgets.Body)
			})
			widgets.Button(c.Key(model.Model), title, false, func() {
				change(action, model.Model, 0)
			}).Disabled(busy || action == "")
		})
		if reason := widgets.Fallback(model.Error, model.Failed); reason != "" {
			widgets.Paragraph(c, core.ErrorText(errors.New(reason)))
		}
		widgets.Rule(c)
	}
	if !image && state.On && state.Installed {
		threshold := func(score float64) string { return fmt.Sprintf("%g", score) }
		choices := []widgets.NamedValue{{Name: "默认 " + threshold(state.DefaultScore)}}
		value := ""
		if state.MinScore != state.DefaultScore {
			value = threshold(state.MinScore)
		}
		for _, score := range []float64{pii.Floor, .6, .7, .8, .9, .95, state.MinScore} {
			if score >= pii.Floor && score < 1 && score != state.DefaultScore && !slices.ContainsFunc(choices, func(v widgets.NamedValue) bool { return v.Value == threshold(score) }) {
				choices = append(choices, widgets.NamedValue{Name: threshold(score), Value: threshold(score)})
			}
		}
		widgets.Row(c, 46).Children(func() {
			widgets.Flex(widgets.Label(c, "置信度阈值", 14, widgets.Ink))
			widgets.SelectValue(c, "置信度阈值", value, choices, func(s string) {
				var score float64
				if s != "" {
					if _, err := fmt.Sscan(s, &score); err != nil {
						return
					}
				}
				change("score", state.Model, score)
			}).Width(172).Disabled(busy)
		})
	}
	if state.On && !state.Downloading {
		label := "关闭本机模型"
		if image {
			label = "改用系统识别"
		}
		widgets.Row(c, 46).Children(func() {
			widgets.Button(c, label, false, func() { change("off", "", 0) }).Disabled(busy)
		})
	}
}
