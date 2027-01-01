package resources

import (
	"cmp"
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
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type marketEntry struct {
	title, note, have string
	repo              string
	custom            *library.Custom
	skill             *library.MarketSkill
	server            *library.MarketServer
}

func marketRepoEntries(repos []library.SkillRepo, byStars bool) []marketEntry {
	if byStars {
		// SkillRepos shares its cached answer with the next search.
		repos = slices.Clone(repos)
		slices.SortStableFunc(repos, func(a, b library.SkillRepo) int { return cmp.Compare(b.Stars, a.Stars) })
	}
	entries := make([]marketEntry, 0, len(repos))
	for _, r := range repos {
		entries = append(entries, marketEntry{
			title: r.Repo, repo: r.Repo, note: "GitHub 仓库（" + widgets.Number(r.Stars) + " 星），打开后选择技能",
			skill: &library.MarketSkill{Description: bundleText(r.About), Icon: r.Icon},
		})
	}
	return entries
}

func searchSkillRepos(query string) (*marketResults, error) {
	if len(query) < 2 || strings.ContainsAny(query, `/\`) || privateSearchTerm(query) {
		return nil, errors.New("请输入关键词。已有仓库地址可返回「安装技能」直接填写")
	}
	repos, err := library.SkillRepos(query)
	if err != nil {
		return nil, errors.New("GitHub 搜索暂不可用，请稍后重试")
	}
	page, err := marketResponse(marketRepoEntries(repos, false), nil)
	page.repos = repos
	return page, err
}

func readMarket(kind, query string) ([]marketEntry, error) {
	if looksLikeServerConfig(query) {
		return nil, invalidServerConfig
	}
	if kind == "MCP 服务" && privateMarketAddress(query) && (strings.HasPrefix(query, "https://") || strings.HasPrefix(query, "http://")) {
		return marketServerEntries(query, nil), nil
	}
	if privateSearchTerm(query) || privateMarketAddress(query) {
		return nil, errors.New("请使用不含凭据的关键词")
	}
	if kind == "技能" {
		skills, err := library.MarketSkills(query)
		return marketSkillEntries(query, skills), err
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
		if own := ownMCPInfo(s.ID); own.title != "" {
			s.Unready = own.issue
			note = own.title + "，" + own.summary()
		}
		out = append(out, marketEntry{title: bundleText(widgets.Fallback(s.Title, s.Name)), note: bundleText(note), have: s.Have, server: s})
	}
	return out
}

type marketResults struct {
	texts       translations
	entries     []marketEntry
	byInstalls  []marketEntry
	repos       []library.SkillRepo
	byStars     bool
	partial     bool
	hasAvatars  bool
	remoteIcons bool
}

// Keep the provider ranking intact. Entries in both lists refer to the
// same skill so sorting never drops descriptions or changes install targets.
func (p *marketResults) skillRanking(c *ui.Context, enabled *bool) []marketEntry {
	if p.byInstalls == nil {
		return p.entries
	}
	widgets.SwitchRow(c, "按安装量排序", *enabled, false, func(on bool) { *enabled = on })
	if *enabled {
		return p.byInstalls
	}
	return p.entries
}

func marketResponse(entries []marketEntry, err error) (*marketResults, error) {
	if err != nil && len(entries) == 0 {
		return nil, errors.New("市场读取失败，请点击「搜索」重试。")
	}
	hasAvatars := slices.ContainsFunc(entries, func(item marketEntry) bool {
		return marketAvatar.MatchString(item.iconURL())
	})
	page := &marketResults{entries: entries, partial: err != nil, hasAvatars: hasAvatars}
	if len(entries) > 1 && !slices.ContainsFunc(entries, func(e marketEntry) bool { return e.skill == nil }) &&
		slices.ContainsFunc(entries, func(e marketEntry) bool { return e.skill.Installs > 0 }) {
		page.byInstalls = slices.Clone(entries)
		slices.SortStableFunc(page.byInstalls, func(a, b marketEntry) int {
			return cmp.Compare(b.skill.Installs, a.skill.Installs)
		})
	}
	return page, nil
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
	var github, byInstalls bool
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
		term := strings.TrimSpace(query)
		if kind == "MCP 服务" && looksLikeServerConfig(term) {
			query = ""
			d.pasteServerConfig(lib, dir, term, done)
			return
		}
		clear()
		repos := github
		core.LoadData(d.Runtime, &results, true, func(ctx context.Context) (*marketResults, error) {
			if repos {
				return searchSkillRepos(term)
			}
			if kind == "技能" && (privateMarketAddress(term) || privateSearchTerm(term)) {
				return nil, errors.New("请使用不含凭据的关键词。已有仓库地址可返回「安装技能」直接填写。")
			}
			if kind == "MCP 服务" && !privateMarketAddress(term) && privateSearchTerm(term) {
				return nil, errors.New("检测到可能的凭据，请在「手动填写」或「导入 JSON」中配置。")
			}
			return marketResponse(readMarket(kind, term))
		})
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Width: 560, Dismiss: clear, FullBody: func(c *ui.Context) {
		if project != nil {
			widgets.KeyValue(c, "分配给项目", dir)
		}
		if kind == "技能" {
			const skills, repos = "推荐与 skills.sh", "GitHub 仓库"
			current := skills
			if github {
				current = repos
			}
			widgets.ChoiceTabs(c, "技能来源", current, widgets.Values([]string{skills, repos}), func(next string) {
				if next == current {
					return
				}
				clear()
				github = next == repos
				// Switching sources must not forward a previous search.
				if !github && query == "" {
					open()
				}
			})
		}
		widgets.Row(c, 50).Gap(8).Children(func() {
			field := widgets.Flex(widgets.SearchField(c, title+"搜索", &query, hint)).Label(i18n.T(title + "搜索")).OnSubmit(open)
			if privateMarketAddress(query) || privateSearchTerm(query) {
				field.Password()
			}
			widgets.Button(c, "搜索", true, open).Disabled(github && strings.TrimSpace(query) == "")
			if page := results.Data; page != nil && !results.Busy && len(page.entries) > 0 && i18n.Lang() != "en" {
				widgets.MoreMenu(c, "市场简介", func(m *ui.Menu) {
					if m.Item(i18n.T("翻译简介")).Subtitle(i18n.T("本次已读取的简介")).Chosen() {
						d.translateDescriptions(&page.texts, false, page.abouts(details))
					}
					if page.texts.available() && m.Item(i18n.T(page.texts.toggleLabel())).Chosen() {
						page.texts.original = !page.texts.original
					}
				})
			}
		})
		if kind == "MCP 服务" {
			widgets.Row(c, 44).Gap(8).Children(func() {
				widgets.IconButton(c, "plus", "手动填写", false, func() { d.newServerForm(lib, nil, dir, done) })
				widgets.IconButton(c, "copy", "导入 JSON", false, func() {
					initial := ""
					if looksLikeServerConfig(query) {
						initial, query = query, ""
					}
					d.pasteServerConfig(lib, dir, initial, done)
				})
			})
		}
		if github {
			widgets.Paragraph(c, "搜索会将关键词发送给 GitHub。打开仓库后可预览并选择要安装的技能。")
		}
		if results.Busy {
			widgets.Paragraph(c, "正在查询市场…")
		} else if results.Issue != "" {
			widgets.Paragraph(c, results.Issue)
		} else if page := results.Data; page != nil {
			if len(page.repos) > 1 {
				widgets.SwitchRow(c, "按 GitHub 星数排序", page.byStars, false, func(on bool) {
					page.byStars = on
					page.entries = marketRepoEntries(page.repos, on)
				})
			}
			if page.partial {
				widgets.Button(c, "部分来源读取失败，点击重试", false, open)
			}
			if len(page.entries) == 0 {
				widgets.Empty(c, "暂无匹配项目")
				return
			}
			page.iconChoice(c, details)
			entries := page.skillRanking(c, &byInstalls)
			widgets.List(c.Key(&entries[0]), nil, len(entries), func(i int) {
				item := entries[i]
				icon := details.populate(d.Runtime, &item, page.remoteIcons)
				item.translatedRow(c.Key(i), kind, icon, page.texts, func() {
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
	case item.repo != "":
		d.readSource(lib, "技能", "https://github.com/"+item.repo, dir, done)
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
		for _, row := range lib.Categories["MCP 服务"] {
			if row.Name == item.have {
				d.serverOverview(lib, row)
				return
			}
		}
		d.Tell("服务已变更，请刷新资源库后重试")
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
		return d.marketInstallSheet(ctx, lib, item, values, project, done)
	})
}

func (d *Library) marketInstallSheet(ctx context.Context, lib *ResourceLibrary, item marketEntry, values map[string]string, project string, done func(string)) (*core.Sheet, error) {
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
	title := "安装技能"
	var name string
	var own mcpInfo
	if item.server != nil {
		title = "安装 MCP 服务"
		own = ownMCPInfo(item.server.ID)
		name = marketServerName(lib, item.server.Name)
		if item.server.Transport == "sse" && project != "" {
			targets = slices.DeleteFunc(targets, func(a assignment) bool { return library.ProjectNoSSE(a.agent.ID) })
		}
	}
	form := &core.Sheet{Back: true, Title: title, Submit: "确认安装", Body: func(c *ui.Context) {
		if own.title != "" {
			widgets.KeyValue(c, item.title, "Magpie 内置服务")
			d.showMCPInfo(c, own)
		} else {
			widgets.KeyValue(c, item.title, item.note)
		}
		if name != "" {
			widgets.KeyValue(c, "入库名称", name)
		}
		if description != "" && own.title == "" {
			widgets.Paragraph(c, bundleText(description))
		}
		if s := item.server; s != nil && s.SignIn {
			widgets.Paragraph(c, "首次使用时由 Agent 打开浏览器登录。")
		}
		if s := item.server; s != nil {
			if note := mcpAccessHint(s.ID); note != "" {
				widgets.Paragraph(c, note)
			}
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
}
