package connections

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func modelIDSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func (p ProviderInfo) validateModelIDs(ids []string, mappings map[string]string) error {
	if len(p.noAPI) == 0 && len(mappings) == 0 {
		return nil
	}
	existing := modelIDSet(p.picks)
	mapped := make(map[string]string, len(mappings))
	for local, original := range mappings {
		mapped[original] = local
	}
	for _, id := range ids {
		if existing[id] {
			continue
		}
		if p.noAPI[id] {
			return fmt.Errorf("模型 %s 缺少对应的 API 地址", id)
		}
		if local := mapped[id]; local != "" && mappings[id] == "" {
			return fmt.Errorf("模型 %s 已映射为 %s，请使用本地 ID", id, local)
		}
	}
	return nil
}

// Keep explicit picks in their saved order, including hidden ones. Excluding
// a match is the only operation that has to turn a rule into a fixed list.
func (p ProviderInfo) toggleModels(targets []string, enable bool) ([]string, []string) {
	ids, patterns := p.selection(), p.patterns
	picked := modelIDSet(ids)
	if enable {
		for _, id := range targets {
			if !picked[id] && !p.Allowed[id] {
				ids = append(ids, id)
				picked[id] = true
			}
		}
		return ids, patterns
	}
	remove := modelIDSet(targets)
	for _, id := range targets {
		if p.accountAdded[id] {
			delete(remove, id)
		} else if p.matched[id] {
			patterns = nil
		}
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return remove[id] })
	if len(patterns) == 0 && (len(p.patterns) != 0 || len(ids) == 0) {
		// An empty selection disables even account-specific additions.
		for _, m := range p.Models {
			if !remove[m.ID] && !picked[m.ID] {
				ids = append(ids, m.ID)
				picked[m.ID] = true
			}
		}
	}
	return ids, patterns
}

type modelBatch struct {
	enable, disable, test []string
	missing, fixed        int
}

func (p ProviderInfo) modelBatch(shown []widgets.Item) modelBatch {
	var batch modelBatch
	picked := modelIDSet(p.picks)
	for _, m := range shown {
		switch {
		case p.Allowed[m.ID]:
			batch.test = append(batch.test, m.ID)
			if p.accountAdded[m.ID] {
				batch.fixed++
			} else {
				batch.disable = append(batch.disable, m.ID)
			}
		case p.noAPI[m.ID]:
			batch.missing++
		case !picked[m.ID]:
			batch.enable = append(batch.enable, m.ID)
		}
	}
	return batch
}

func (d *Manager) modelBatchMenu(menu *ui.Menu, p ProviderInfo, shown []widgets.Item, filter string) {
	batch := p.modelBatch(shown)
	if menu.Item(i18n.T("批量编辑模型")).Chosen() {
		d.editModelSelection(p, shown)
	}
	menu.Separator()
	scope := "全部"
	if filter != "" || d.modelQuery != "" {
		scope = "筛选结果"
	}
	if menu.Item(i18n.F("启用%s (%d)", i18n.T(scope), len(batch.enable))).Disabled(len(batch.enable) == 0).Chosen() {
		d.confirmModelBatch(p, batch.enable, true, batch.missing)
	}
	if menu.Item(i18n.F("停用%s (%d)", i18n.T(scope), len(batch.disable))).Disabled(len(batch.disable) == 0).Chosen() {
		d.confirmModelBatch(p, batch.disable, false, batch.fixed)
	}
	if menu.Item(i18n.F("测试已选模型 (%d)", len(batch.test))).Disabled(!p.Ready || len(batch.test) == 0).Chosen() {
		d.testProviderModels(p, batch.test)
	}
}

func modelReviewList(c *ui.Context, ids []string) {
	ui.List(c.Key("复核模型"), nil, len(ids), func(i int) {
		widgets.Row(c, 30).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, ids[i], 14, widgets.Ink)).TruncateMiddle(), ids[i])
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(float32(min(len(ids), 5) * 30))
}

func (d *Manager) confirmModelBatch(p ProviderInfo, targets []string, enable bool, skipped int) {
	ids, patterns := p.toggleModels(targets, enable)
	verb, reason := "停用", "账号或密钥单独添加"
	if enable {
		verb, reason = "启用", "缺少对应 API 地址"
	}
	d.Host.PromptSheet(&core.Sheet{
		Title: i18n.F("%s %d 个模型", i18n.T(verb), len(targets)), Submit: verb,
		Body: func(c *ui.Context) {
			widgets.KeyValue(c, "供应商", p.Name)
			if len(p.patterns) > 0 && len(patterns) == 0 {
				widgets.Paragraph(c, "此次停用包含自动匹配的模型，将移除匹配条件，并把其余匹配结果保存为固定列表。")
			} else if len(patterns) != 0 {
				widgets.Paragraph(c, "保存后继续按现有条件自动匹配新模型。")
			}
			if len(ids)+len(patterns) == 0 {
				widgets.Paragraph(c, "停用后将切换到「仅统计」，所有模型停止提供。")
			} else if p.Mode != "selected" {
				widgets.Paragraph(c, "将从「"+widgets.NameOf(modelModes, p.Mode)+"」切换到「自选」，按当前模型列表保存。")
			}
			if enable && p.Mode == "none" && len(p.accountAdded) > 0 {
				widgets.Paragraph(c, "退出「仅统计」后，账号或密钥单独添加的模型也会恢复提供。")
			}
			if skipped > 0 {
				widgets.Paragraph(c, i18n.F("跳过 %d 个%s的模型。", skipped, i18n.T(reason)))
			}
			modelReviewList(c, targets)
		},
		Apply: func(ctx context.Context) (string, error) {
			return "", p.saveModels(ctx, "selected", ids, patterns)
		},
	})
}
