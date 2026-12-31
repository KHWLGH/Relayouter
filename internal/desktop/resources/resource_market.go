package resources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type marketEntry struct {
	title, note, have string
	custom            *library.Custom
	skill             *library.MarketSkill
	server            *library.MarketServer
}

func readMarket(kind, query string) ([]marketEntry, error) {
	if kind == "技能" {
		skills, err := library.MarketSkills(query)
		return marketSkillEntries(query, skills), err
	}
	// A private endpoint belongs in the connection editor. Even parts of
	// its path can become remote registry search terms.
	if privateMarketAddress(query) {
		return marketServerEntries(query, nil), nil
	}
	servers, err := library.MarketServers(query)
	return marketServerEntries(query, servers), err
}

func privateMarketAddress(query string) bool {
	return strings.Contains(query, "://") && (!core.PublicEndpoint(query) || bundleSourceCredentials(query))
}

// These skills invoke Magpie CLI commands outside Relayouter's helpers.
// The HTTP API skill, the sessions MCP helper and other publishers are independent.
func needsMagpieCLI(s *library.MarketSkill) bool {
	if !strings.EqualFold(s.Source, "magpie-community/plugins") {
		return false
	}
	switch s.SkillID {
	case "magpie-setup", "magpie-quota", "magpie-sessions":
		return true
	}
	return false
}

func marketSkillEntries(query string, skills []library.MarketSkill) []marketEntry {
	browse := strings.TrimSpace(query) == ""
	out := make([]marketEntry, 0, len(skills))
	for i := range skills {
		s := &skills[i]
		title := widgets.Fallback(s.Name, s.SkillID)
		note := s.Source
		if needsMagpieCLI(s) {
			if browse && s.Have == "" {
				continue
			}
			note += "  需原版 Magpie CLI"
		}
		if s.Installs > 0 {
			note += "  " + widgets.Number(s.Installs) + " 次安装"
		}
		out = append(out, marketEntry{title: bundleText(title), note: bundleText(note), have: s.Have, skill: s})
	}
	return out
}

func marketServerEntries(query string, servers []library.MarketServer) []marketEntry {
	var out []marketEntry
	if custom := library.CustomAt(query, servers); custom != nil {
		// CustomAt treats localhost without a dotted host as a repository.
		if u, err := url.Parse(query); err == nil && u.Hostname() != "" && !strings.Contains(u.Hostname(), ".") && (u.Scheme == "http" || u.Scheme == "https") {
			custom = &library.Custom{Name: u.Hostname(), Transport: "http", URL: query}
		}
		note := widgets.Fallback(custom.Command, custom.Transport)
		out = append(out, marketEntry{title: "按地址添加", note: note + "  核对连接设置", custom: custom})
	}
	for i := range servers {
		s := &servers[i]
		note := widgets.Fallback(s.Runs, s.Transport)
		if s.Publisher != "" {
			note += "  " + s.Publisher
		}
		out = append(out, marketEntry{title: bundleText(widgets.Fallback(s.Title, s.Name)), note: bundleText(note), have: s.Have, server: s})
	}
	return out
}

type marketResults struct {
	entries     []marketEntry
	partial     bool
	hasAvatars  bool
	remoteIcons bool
}

func marketResponse(entries []marketEntry, err error) (*marketResults, error) {
	if err != nil && len(entries) == 0 {
		return nil, errors.New("市场读取失败，点击重试")
	}
	hasAvatars := slices.ContainsFunc(entries, func(item marketEntry) bool {
		return marketAvatar.MatchString(item.iconURL())
	})
	return &marketResults{entries: entries, partial: err != nil, hasAvatars: hasAvatars}, nil
}

func (d *Library) OpenResourceMarket(lib *ResourceLibrary, kind string) {
	switch kind {
	case claudeKind:
		d.claudeMarket(lib)
		return
	case piKind:
		d.installPi(lib)
		return
	}
	d.openMarket(lib, kind, d.projectFilter, d.Tell)
}

func (d *Library) openMarket(lib *ResourceLibrary, kind, dir string, done func(string)) {
	project, err := installProject(lib.projects, dir)
	if err != nil {
		d.Tell(err.Error())
		return
	}
	var query string
	var results core.Dataset[marketResults]
	details := make(marketDetails)
	title, hint := "技能市场", "输入关键词，回车搜索"
	if kind == "MCP 服务" {
		title, hint = "添加 MCP 服务", "搜索市场或粘贴 MCP、npm、PyPI 地址"
	}
	clear := func() {
		core.DiscardData(&results)
		details.discard()
	}
	open := func() {
		clear()
		term := strings.TrimSpace(query)
		core.LoadData(d.Runtime, &results, true, func(ctx context.Context) (*marketResults, error) {
			return marketResponse(readMarket(kind, term))
		})
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Width: 560, Dismiss: clear, FullBody: func(c *ui.Context) {
		if project != nil {
			widgets.KeyValue(c, "分配给项目", dir)
		}
		widgets.Row(c, 50).Gap(8).Children(func() {
			field := widgets.Flex(widgets.SearchField(c, title+"搜索", &query, hint)).OnSubmit(open)
			if kind == "MCP 服务" && privateMarketAddress(query) {
				field.Password()
			}
			widgets.Button(c, "搜索", true, open)
			if kind == "MCP 服务" {
				widgets.Button(c, "手动填写", false, func() { d.newServerForm(lib, nil, dir, done) })
			}
		})
		if results.Busy {
			widgets.Paragraph(c, "正在查询市场…")
		} else if results.Issue != "" {
			widgets.Button(c, results.Issue, false, open)
		} else if page := results.Data; page != nil {
			if page.partial {
				widgets.Button(c, "部分来源读取失败，点击重试", false, open)
			}
			if len(page.entries) == 0 {
				widgets.Empty(c, "暂无匹配项目")
				return
			}
			page.iconChoice(c, details)
			widgets.List(c.Key(page), nil, len(page.entries), func(i int) {
				item := page.entries[i]
				icon := details.populate(d.Runtime, &item, page.remoteIcons)
				item.row(c.Key(i), kind, icon, func() {
					d.openMarketEntry(lib, project, item, done)
				})
			})
		}
	}})
	open()
}

func (d *Library) openMarketEntry(lib *ResourceLibrary, project *library.Project, item marketEntry, done func(string)) {
	dir := ""
	if project != nil {
		dir = project.Dir
	}
	switch {
	case item.custom != nil:
		d.newServerForm(lib, item.custom, dir, done)
	case item.have != "" && project != nil:
		kind := "MCP 服务"
		if item.skill != nil {
			kind = "技能"
		}
		d.assignMarketResource(lib, project, kind, item.have, done)
	case item.have != "" && item.skill != nil:
		d.editSkill(item.have, "")
	case item.have != "":
		d.editServer(item.have)
	case item.server != nil && len(item.server.Inputs) > 0:
		d.marketInputsIn(lib, item, dir, done)
	default:
		d.reviewMarket(lib, item, nil, dir, done)
	}
}

func (d *Library) assignMarketSkill(lib *ResourceLibrary, project *library.Project, name string, done func(string)) {
	d.assignMarketResource(lib, project, "技能", name, done)
}

func (d *Library) assignMarketResource(lib *ResourceLibrary, project *library.Project, kind, name string, done func(string)) {
	for _, row := range lib.Categories[kind] {
		if row.Name == name {
			d.assignProject(lib, project, kind, row, done)
			return
		}
	}
	d.Tell(kind + "已变更，请刷新资源库后重试")
}

func (d *Library) marketInputs(lib *ResourceLibrary, item marketEntry) {
	d.marketInputsIn(lib, item, d.projectFilter, d.Tell)
}

func (d *Library) marketInputsIn(lib *ResourceLibrary, item marketEntry, dir string, done func(string)) {
	inputs := item.server.Inputs
	values := make([]string, len(inputs))
	form := &core.Sheet{Back: true, Title: item.title, Submit: "检查并预览"}
	form.Body = func(c *ui.Context) {
		if dir != "" {
			widgets.KeyValue(c, "分配给项目", dir)
		}
		widgets.Paragraph(c, bundleText(item.server.Description))
		for i, input := range inputs {
			title := widgets.Fallback(input.Label, input.Key)
			if input.Required {
				title += "（必填）"
			}
			field := widgets.Input(c.Key(i), bundleText(title), bundleText(input.Placeholder), &values[i])
			if input.Secret {
				field.Password()
			}
			if input.Description != "" {
				widgets.Paragraph(c, bundleText(input.Description))
			}
		}
	}
	form.SubmitLocal = func() {
		args := make(map[string]string, len(inputs))
		for i, input := range inputs {
			v := strings.TrimSpace(values[i])
			if input.Required && v == "" {
				form.Issue = "请填写 " + bundleText(widgets.Fallback(input.Label, input.Key))
				return
			}
			args[input.Key] = v
		}
		d.reviewMarket(lib, item, args, dir, done)
	}
	d.Host.PromptSheet(form)
}

func (d *Library) reviewMarket(lib *ResourceLibrary, item marketEntry, values map[string]string, project string, done func(string)) {
	prepare := d.Host.Prepare
	if item.skill != nil {
		prepare = d.prepareSkillDownload
	}
	prepare("安装预览", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		var report *skillscan.Report
		var err error
		kind := "技能"
		var description string
		if s := item.skill; s != nil {
			description = s.Description
			report, err = library.ScanMarketSkillCtx(ctx, s.Source, s.SkillID)
		} else {
			kind = "MCP 服务"
			description = item.server.Description
			report, err = library.ScanMarketServer(item.server.ID, values)
		}
		if err != nil || report == nil {
			return nil, fmt.Errorf("无法检查%s，请重新搜索并检查来源", kind)
		}
		targets := installTargets(lib, kind, project)
		var name string
		if item.server != nil {
			name = marketServerName(lib, item.server.Name)
			if item.server.Transport == "sse" && project != "" {
				targets = slices.DeleteFunc(targets, func(a assignment) bool { return library.ProjectNoSSE(a.agent.ID) })
			}
		}
		form := &core.Sheet{Back: true, Title: "安装" + kind, Submit: "确认安装", Body: func(c *ui.Context) {
			widgets.KeyValue(c, item.title, item.note)
			if name != "" {
				widgets.KeyValue(c, "入库名称", name)
			}
			if description != "" {
				widgets.Paragraph(c, bundleText(description))
			}
			if s := item.server; s != nil && s.SignIn {
				widgets.Paragraph(c, "首次使用时由 Agent 打开浏览器登录。")
			}
			bundleFindings(c, report)
			pickAgents(c, targets)
			installScope(c, project, chosenAgents(targets))
		}, Apply: func(ctx context.Context) (string, error) {
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			// A nil list means every compatible Agent in both market APIs.
			agents := chosenAgents(targets)
			if s := item.skill; s != nil {
				if project != "" && len(agents) == 0 {
					return "", errors.New("请选择在此项目中使用技能的 Agent")
				}
				ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				defer cancel()
				result, err := library.InstallMarketSkillSeen(ctx, s.Source, s.SkillID, project, agents, "")
				var unseen *library.UnseenError
				if errors.As(err, &unseen) {
					return "", errors.New("下载内容的警告有变化，请重新打开安装预览")
				}
				return changeResult("已安装技能", libraryResult(result, err))
			}
			return installServer(ctx, lib, project, name, item.server.Transport, agents, func(global []string) (*library.Result, error) {
				return library.InstallServer(item.server.ID, values, global)
			})
		}, Success: done}
		if item.skill != nil {
			trackSkillDownload(form)
		}
		return form, nil
	})
}
