package connections

import (
	"context"
	"fmt"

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
			if p.accountAdded[m.ID] || p.matched[m.ID] {
				batch.fixed++
			} else {
				batch.disable = append(batch.disable, m.ID)
			}
		case p.noAPI[m.ID] || p.away[m.ID]:
			batch.missing++
		case !picked[m.ID]:
			batch.enable = append(batch.enable, m.ID)
		}
	}
	return batch
}

func modelReviewList(c *ui.Context, ids []string) {
	ui.List(c.Key("复核模型"), nil, len(ids), func(i int) {
		widgets.Row(c, 30).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, ids[i], 14, widgets.Ink)).TruncateMiddle(), ids[i])
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(float32(min(len(ids), 5) * 30))
}

func (d *Manager) confirmModelBatch(p ProviderInfo, targets []string, enable bool, skipped int) {
	draft := newProviderModelDraft(p)
	draft.toggle(targets, enable)
	verb, reason := "停用", "账号或密钥单独添加"
	if enable {
		verb, reason = "启用", "缺少对应 API 地址"
	}
	d.Host.PromptSheet(&core.Sheet{
		Title: i18n.F("%s %d 个模型", i18n.T(verb), len(targets)), Submit: verb,
		Body: func(c *ui.Context) {
			widgets.KeyValue(c, "供应商", p.Name)
			if len(p.patterns) > 0 {
				widgets.Paragraph(c, "保存后继续按现有条件自动匹配新模型。")
			}
			if draft.view.Mode == "none" {
				widgets.Paragraph(c, "停用后将切换到「仅看用量」，所有模型停止提供。")
			}
			if enable && p.Mode == "none" && len(p.accountAdded) > 0 {
				widgets.Paragraph(c, "退出「仅看用量」后，账号或密钥单独添加的模型也会恢复提供。")
			}
			if skipped > 0 {
				widgets.Paragraph(c, i18n.F("跳过 %d 个%s的模型。", skipped, i18n.T(reason)))
			}
			modelReviewList(c, targets)
		},
		Apply: func(ctx context.Context) (string, error) {
			return "", draft.save(ctx)
		},
	})
}
