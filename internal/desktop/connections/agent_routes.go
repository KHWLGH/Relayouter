package connections

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (a AgentInfo) configuredRoute() string {
	f, o := a.configuredModel()
	if f.ID == "" {
		return "在 Agent 内选择模型"
	}
	model := widgets.Fallback(f.Note, "使用默认模型")
	if o != nil && f.Note != "" {
		switch {
		case o.Direct != "" && !o.Via:
			model = "直连 " + o.Direct + " · " + f.Note
		case agentGroup(o):
			model = "路由组 · " + widgets.Fallback(o.Label, o.Ref)
			if o.Label != "" && o.Label != o.Ref {
				model += " · " + o.Ref
			}
		case o.Ref != "":
			model = "网关 · " + o.Ref
		case o.Via:
			model = "经网关 · " + f.Note
		}
	}
	if f.ID != "model" {
		return f.Name + " · " + model
	}
	return model
}

// Session imports, other computers and a sibling WSL installation are
// not evidence of this Agent's gateway route.
func recentAgentRequest(page *stats.Page, id string) *stats.Request {
	if page == nil || id == "" {
		return nil
	}
	var latest *stats.Request
	for _, p := range []*stats.Page{page, page.Through} {
		if p == nil {
			continue
		}
		for i := range p.Rows {
			r := &p.Rows[i]
			if r.Agent != id || r.Remote || r.Source != usage.SourceGateway || r.At.IsZero() {
				continue
			}
			if latest == nil || r.At.After(latest.At) || r.At.Equal(latest.At) && latest.FailedTry && !r.FailedTry {
				latest = r
			}
		}
	}
	return latest
}

type agentRequestLookup struct {
	page   *stats.Page
	result core.Dataset[stats.Page]
}

func (d *Manager) agentRequest(row ui.Element, id string) (*stats.Request, string) {
	page := d.Page
	if page == nil || page.Query.Period != d.Query.Period {
		return nil, "暂无请求记录"
	}
	if r := recentAgentRequest(page, id); r != nil && page.Query.Overview() {
		return r, ""
	}
	// The overview samples the latest 100 requests across all agents.
	// On a miss, query the index once for this agent and time range.
	if d.Index == nil || d.Win == nil {
		return recentAgentRequest(page, id), "当前记录中暂无网关请求"
	}
	lookup := ui.Local(row, id, func() agentRequestLookup { return agentRequestLookup{} })
	if lookup.page != page {
		core.DiscardData(&lookup.result)
		lookup.page = page
		q, index := d.Base(), d.Index
		q.Agent, q.Source, q.Computer = id, usage.SourceGateway, usage.ThisComputer
		core.LoadData(d.Runtime, &lookup.result, false, func(ctx context.Context) (*stats.Page, error) {
			return index.Read(ctx, q)
		})
	}
	if lookup.result.Busy {
		return nil, "正在读取网关请求…"
	}
	if lookup.result.Issue != "" {
		return nil, "读取失败，请刷新"
	}
	return recentAgentRequest(lookup.result.Data, id), "所选时段暂无网关请求"
}

func agentRequestText(r *stats.Request) (string, string) {
	served := widgets.Fallback(r.Served, widgets.Fallback(r.Wire, r.Model))
	model := served
	if served == "" {
		model = widgets.Fallback(r.Requested, r.Provider)
	} else if r.Provider != "" && !strings.HasPrefix(served, r.Provider+"/") {
		separator := "/"
		if strings.Contains(served, "/") {
			separator = " · "
		}
		model = r.Provider + separator + served
	}
	if r.Requested != "" && r.Requested != model && r.Requested != served {
		model = r.Requested + " → " + model
	}
	model = widgets.Fallback(model, "模型未记录")
	if r.Status != "" && r.Status != "成功" {
		model = r.Status + " · " + model
	}
	tip := []string{r.At.Format("2006-01-02 15:04:05") + " · " + r.Status}
	for _, pair := range [][2]string{{"请求", r.Requested}, {"路由", r.Model}, {"供应商", r.Provider}, {"上游模型", r.Wire}, {"上游服务", r.Target}, {"应答", r.Served}, {"推理", r.Effort}} {
		if pair[1] != "" {
			tip = append(tip, pair[0]+"  "+pair[1])
		}
	}
	if r.Route != 0 {
		tip = append(tip, fmt.Sprintf("路由 #%d", r.Route))
	}
	return model, strings.Join(tip, "\n")
}

func (d *Manager) agentRoutes(c *ui.Context, a AgentInfo) {
	route := a.configuredRoute()
	widgets.Row(c, 26).Gap(10).Children(func() {
		widgets.Label(c, "配置路由", 12, widgets.Body)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, route, 13, widgets.Ink)).FontWeight(600), route)
	})
	row := widgets.Row(c, 25).Gap(10)
	r, empty := d.agentRequest(row, a.ID)
	row.Children(func() {
		widgets.Label(c, "最近请求", 12, widgets.Body)
		if r == nil {
			widgets.Flex(widgets.Label(c, empty, 13, widgets.Body))
			return
		}
		title, tip := agentRequestText(r)
		open := func() {
			q := d.Base()
			q.Agent, q.Source, q.Computer, q.Route = a.ID, usage.SourceGateway, usage.ThisComputer, r.Route
			d.Host.Requests(q)
		}
		widgets.Tip(c, widgets.Flex(widgets.TextAction(c, "查看最近请求", open)).Height(24).Gap(4), tip).Children(func() {
			if r.Provider != "" {
				widgets.Brand(c, r.Provider, d.ProviderIcons[r.Provider], 16)
			}
			widgets.Flex(widgets.Label(c, title, 13, widgets.Ink))
			widgets.Label(c, r.At.Format("01-02 15:04"), 12, widgets.Body)
			widgets.Icon(c, "next", 13, widgets.Body)
		})
	})
}
