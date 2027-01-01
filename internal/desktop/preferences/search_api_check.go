package preferences

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type searchReport struct {
	revision [sha256.Size]byte
	text     string
}

func (p *searchPanel) checkActions(c *ui.Context, a searchService, report *searchReport) {
	info := "需要确认后才会发出请求，停用的服务也可测试。"
	if p.Running == nil || p.Running.Server == nil {
		info = "请先启动内置网关，再测试搜索。"
	}
	widgets.FormSection(c, "联网检查", info)
	widgets.Row(c, 48).Gap(8).Children(func() {
		widgets.IconButton(c, "test", "测试搜索", false, func() { p.probe(a, report, false) }).Disabled(p.Saving || p.Running == nil || p.Running.Server == nil)
		if a.quota {
			widgets.IconButton(c, "额度", "查询额度", false, func() { p.probe(a, report, true) }).Disabled(p.Saving)
		}
	})
	if report.revision == p.revision && report.text != "" {
		widgets.Paragraph(c, report.text)
	}
}

// No probe runs when the sheet opens, including for disabled services. Show
// only known result fields, never gateway error bodies, URLs or account names.
func (p *searchPanel) probe(a searchService, report *searchReport, quota bool) {
	verb := "测试搜索"
	note := "将向此服务发送搜索词「magpie」，失败时可能尝试其他启用的密钥。即使服务已停用，也会发出请求，可能消耗额度或产生费用。"
	if quota {
		verb = "查询额度"
		note = fmt.Sprintf("将使用 %d 把已启用的密钥分别向此地址请求 Tavily 用量。即使服务已停用，也会发送密钥。", a.active)
	}
	s := &core.Sheet{Title: verb, Submit: verb, Back: true, Resume: true, Transient: true, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "Gateway", a.v.Name, a.target(), widgets.EnabledText(!a.off))
		widgets.Paragraph(c, note)
	}}
	run := p.Running
	var next searchCatalog
	s.Apply = func(ctx context.Context) (string, error) {
		apis, err := p.current()
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(apis, func(item provider.SearchAPI) bool { return item.Vendor == a.v.ID })
		if i < 0 {
			return "", core.ErrChanged
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var message string
		switch {
		case quota:
			message = searchQuotaText(a, gateway.SearchQuotas(ctx, apis[i], true))
		case run != nil && run.Server != nil:
			message = searchCheckText(run.Server.CheckSearchAPI(ctx, a.v.ID))
		default:
			message = "请先启动内置网关。"
		}
		next, err = readSearchCatalog()
		if err == nil && next.revision != p.revision {
			return "", core.ErrChanged
		}
		return message, err
	}
	s.Success = func(message string) {
		p.searchCatalog = next
		*report = searchReport{revision: p.revision, text: message}
	}
	p.Host.PromptSheet(s)
}

func searchCheckText(result gateway.PipelineCheck) string {
	if result.OK {
		return fmt.Sprintf("搜索成功，耗时 %d 毫秒。", result.Millis)
	}
	raw := strings.ToLower(result.Error)
	switch {
	case strings.Contains(raw, "401"), strings.Contains(raw, "403"):
		return "认证被拒，请检查密钥或账号权限。"
	case strings.Contains(raw, "429"):
		return "请求受限，请稍后再试。"
	case strings.Contains(raw, "402"), strings.Contains(raw, "quota"):
		return "服务额度可能不足，请检查用量。"
	case strings.Contains(raw, "deadline"), strings.Contains(raw, "timeout"):
		return "搜索超时，请检查网络和代理。"
	default:
		return "未取得搜索结果，请检查服务地址、网络和密钥状态。"
	}
}

func searchQuotaText(a searchService, rows []gateway.SearchKeyQuota) string {
	var lines []string
	for i, k := range a.keys {
		if k.off {
			continue
		}
		note := "未能读取，请检查密钥或网络"
		if j := slices.IndexFunc(rows, func(q gateway.SearchKeyQuota) bool { return q.Ref == k.ref }); j >= 0 && rows[j].Known {
			q := rows[j]
			note = fmt.Sprintf("已用 %d / %d", q.Used, q.Limit)
			if q.Unlimited {
				note = fmt.Sprintf("已用 %d，无上限", q.Used)
			}
			if q.Of == "plan" {
				note = "账号共享额度，" + note
			}
			if q.UsedUp {
				note += "，额度已用尽"
			}
			if q.PaygoLeft > 0 {
				note += fmt.Sprintf("，按量付费剩余 %d", q.PaygoLeft)
			}
		}
		lines = append(lines, i18n.F("第 %d 把密钥  %s", i+1, note))
	}
	return strings.Join(lines, "\n")
}
