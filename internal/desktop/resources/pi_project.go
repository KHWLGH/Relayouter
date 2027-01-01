package resources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type piProjectItem struct {
	source                                         string
	on, own, adopted, filtered, duplicate, pending bool
}

type piProjectView struct {
	lib       *ResourceLibrary
	project   *library.Project
	revision  [32]byte
	items     []piProjectItem
	instances []library.PiHere
}

func (d *Library) projectPi(lib *ResourceLibrary, p *library.Project) {
	d.openPiProject(lib, p, "", nil)
}

func (d *Library) openPiProject(lib *ResourceLibrary, p *library.Project, source string, instances []library.PiHere) {
	const title = "项目 Pi 包"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if lib == nil || p == nil || !slices.Contains(lib.projects, p) {
			return nil, core.ErrChanged
		}
		if _, err := lib.current(); err != nil {
			return nil, core.ErrChanged
		}
		v, err := readPiProject(lib, p)
		if err != nil {
			return nil, err
		}
		v.instances = instances
		if source != "" {
			return v.selectSource(d, source), ctx.Err()
		}
		return &core.Sheet{Back: true, Title: title, Width: 560, Body: func(c *ui.Context) {
			widgets.RawParagraph(c, p.Dir)
			piLink(c, "添加来源", "指定 npm 包或 Git 仓库", func() {
				d.piSourceForm(lib, "添加项目 Pi 包", func(pkg library.PiMarketPackage) {
					d.Host.PromptSheet(v.selectSource(d, pkg.Source))
				})
			})
			if len(v.items) == 0 {
				widgets.Empty(c, "项目中暂无 Pi 包")
			}
			for i, item := range v.items {
				piLink(c.Key(i), item.title(i), item.status(), func() {
					d.Host.PromptSheet(v.actions(d, item, item.title(i)))
				})
			}
			if n := len(p.PiNotCarried); n > 0 {
				widgets.Paragraph(c, fmt.Sprintf("另有 %d 个旧版项目扩展，仅保留记录。", n))
			}
		}}, ctx.Err()
	})
}

// A full library read can adopt unrelated resources. Inspect only this
// project's file, confined to its root. All writes go through ProjectPi.
func piProjectFile(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("无法打开项目目录")
	}
	defer root.Close()
	data, err := root.ReadFile(".pi/settings.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("无法读取项目的 .pi/settings.json")
	}
	return data, nil
}

// Match Pi's all-empty filters (paused) and partial filters (pi config).
func piProjectEntry(raw json.RawMessage) (item piProjectItem) {
	item.on = true
	item.own = true
	if json.Unmarshal(raw, &item.source) != nil {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields["source"], &item.source) != nil {
			return piProjectItem{}
		}
		set, empty := 0, 0
		for _, key := range []string{"extensions", "skills", "prompts", "themes"} {
			value := fields[key]
			if len(value) == 0 || string(value) == "null" {
				continue
			}
			set++
			var names []string
			if json.Unmarshal(value, &names) == nil && len(names) == 0 {
				empty++
			}
		}
		item.on = empty != 4
		item.filtered = string(fields["autoload"]) == "false" || set > 0 && item.on
	}
	item.source = strings.TrimSpace(item.source)
	return item
}

func readPiProject(lib *ResourceLibrary, p *library.Project) (*piProjectView, error) {
	data, err := piProjectFile(p.Dir)
	if err != nil {
		return nil, err
	}
	v := &piProjectView{lib: lib, project: p, revision: sha256.Sum256(data)}
	var doc map[string]json.RawMessage
	var packages []json.RawMessage
	if b := bytes.TrimSpace(edit.TrimBOM(data)); len(b) > 0 {
		if json.Unmarshal(jsonc.ToJSON(b), &doc) != nil || doc == nil ||
			doc["packages"] != nil && json.Unmarshal(doc["packages"], &packages) != nil {
			return nil, errors.New("请检查项目 .pi/settings.json 的格式和 packages 列表")
		}
	}
	records := make(map[string]library.PiRec)
	for _, rec := range p.PiRecs {
		records[piSourceID(rec.Source)] = rec
	}
	counts := map[string]int{}
	var own []piProjectItem
	for _, raw := range packages {
		item := piProjectEntry(raw)
		if item.source == "" {
			continue
		}
		id := piSourceID(item.source)
		counts[id]++
		if _, managed := records[id]; !managed {
			own = append(own, item)
		}
	}
	for _, source := range slices.Sorted(maps.Keys(p.Pi)) {
		id := piSourceID(source)
		rec, managed := records[id]
		item := piProjectItem{source: source, on: p.Pi[source] == "on", adopted: rec.Orig != nil,
			pending: !managed || counts[id] == 0, duplicate: counts[id] > 1}
		v.items = append(v.items, item)
	}
	for _, item := range own {
		item.duplicate = counts[piSourceID(item.source)] > 1
		v.items = append(v.items, item)
	}
	return v, nil
}

func (x piProjectItem) title(i int) string {
	if piPortable(x.source) {
		return x.source
	}
	return fmt.Sprintf("来源 %d（地址隐藏）", i+1)
}

func (x piProjectItem) status() string {
	state := "已暂停"
	if x.on {
		state = "已启用"
	}
	switch {
	case x.own:
		state += "（项目自有）"
	case x.adopted:
		state += "（已接管）"
	default:
		state += "  资源库分配"
	}
	if x.pending {
		state += "（待同步）"
	}
	if x.filtered {
		state += "，请用 pi config 调整筛选"
	}
	if x.duplicate {
		state += "（来源重复，只读）"
	}
	return state
}

// The project may already pin a different version, or declare this source on
// its own. Show that entry and its actual state instead of adding a second pin.
func (v *piProjectView) selectSource(d *Library, source string) *core.Sheet {
	id := piSourceID(source)
	for i, item := range v.items {
		if piSourceID(item.source) == id {
			return v.actions(d, item, item.title(i))
		}
	}
	return v.confirm(d, piProjectItem{source: source}, source, "添加并启用", "on")
}

func (v *piProjectView) actions(d *Library, item piProjectItem, name string) *core.Sheet {
	return &core.Sheet{Back: true, Title: "管理项目 Pi 包", Body: func(c *ui.Context) {
		widgets.RawParagraph(c, v.project.Dir)
		widgets.Paragraph(c, name)
		widgets.Paragraph(c, item.status())
		if item.filtered || item.duplicate {
			return
		}
		action := func(verb, note, state string) {
			piLink(c, verb, note, func() { d.Host.PromptSheet(v.confirm(d, item, name, verb, state)) })
		}
		if item.own {
			action("接管", "保留项目的原始配置和启停状态", "adopt")
			return
		}
		if piPortable(item.source) {
			if item.on {
				action("暂停", "保留来源，停止加载组件", "off")
			} else {
				action("重新启用", "恢复加载此包", "on")
			}
		}
		note := "移除资源库分配的项目条目"
		if item.adopted {
			note = "结束接管，恢复项目原来的条目"
		}
		action("撤下", note, "removed")
	}}
}

func (v *piProjectView) confirm(d *Library, item piProjectItem, name, verb, state string) *core.Sheet {
	p := v.project
	return &core.Sheet{Back: true, Title: "确认" + verb, Submit: verb, Body: func(c *ui.Context) {
		widgets.RawParagraph(c, p.Dir)
		widgets.Paragraph(c, name)
		if !p.MainOnly {
			widgets.Paragraph(c, "范围包含此项目的关联工作树。")
		}
		widgets.Paragraph(c, "Magpie 将同步项目的 .pi/settings.json。")
		switch state {
		case "on":
			widgets.Paragraph(c, "Pi 下次在项目中启动时可能安装并加载此包。请确认你信任此来源。")
		case "off":
			widgets.Paragraph(c, "保留来源，暂停加载包内的扩展、技能、提示词和主题。")
		case "adopt":
			widgets.Paragraph(c, "接管项目现有条目并保留当前状态，撤下时恢复原始配置。")
		case "removed":
			if item.adopted {
				widgets.Paragraph(c, "结束接管并恢复原始条目，项目可能继续加载此包。")
			} else {
				widgets.Paragraph(c, "撤下项目分配并移除 Magpie 写入的条目。")
			}
		}
	}, Apply: func(ctx context.Context) (string, error) {
		return applyPi(ctx, v.lib, v.instances, func() (string, error) {
			data, err := piProjectFile(p.Dir)
			if err != nil || sha256.Sum256(data) != v.revision || !slices.Contains(v.lib.projects, p) {
				return "", core.ErrChanged
			}
			var res *library.Result
			if state == "adopt" {
				res, err = library.ProjectPiAdopt(p.Dir, item.source)
			} else {
				res, err = library.ProjectPi(p.Dir, item.source, state)
			}
			if err != nil {
				return "", errors.New("项目 Pi 包保存失败，请刷新后核对来源和项目设置")
			}
			if libraryResult(res, nil) != nil {
				return "已保存，部分设置未同步，请检查「同步分配」", nil
			}
			return "已更新项目 Pi 包", nil
		})
	}, Success: d.Tell}
}
