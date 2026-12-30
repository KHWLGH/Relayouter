package resources

import (
	"context"
	"errors"
	"fmt"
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
	skill             *library.MarketSkill
	server            *library.MarketServer
}

func readMarket(kind, query string) ([]marketEntry, error) {
	var out []marketEntry
	if kind == "技能" {
		skills, err := library.MarketSkills(query)
		if err != nil {
			return nil, err
		}
		for i := range skills {
			s := &skills[i]
			title := widgets.Fallback(s.Name, s.SkillID)
			note := s.Source
			if s.Installs > 0 {
				note += " · " + widgets.Number(s.Installs) + " 次安装"
			}
			out = append(out, marketEntry{title: bundleText(title), note: bundleText(note), have: s.Have, skill: s})
		}
	} else {
		servers, err := library.MarketServers(query)
		if err != nil {
			return nil, err
		}
		for i := range servers {
			s := &servers[i]
			note := widgets.Fallback(s.Runs, s.Transport)
			if s.Publisher != "" {
				note += " · " + s.Publisher
			}
			out = append(out, marketEntry{title: bundleText(widgets.Fallback(s.Title, s.Name)), note: bundleText(note), have: s.Have, server: s})
		}
	}
	return out, nil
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
	var project string
	if kind == "技能" {
		project = d.projectFilter
	}
	d.openMarket(lib, kind, project, d.Tell)
}

func (d *Library) openMarket(lib *ResourceLibrary, kind, dir string, done func(string)) {
	var project *library.Project
	if dir != "" {
		for _, p := range lib.projects {
			if p.Dir == dir {
				project = p
				break
			}
		}
		if project == nil {
			d.Tell("项目已移除，请刷新并重新选择项目")
			return
		}
	}
	var query string
	var results core.Dataset[[]marketEntry]
	title := "技能市场"
	if kind == "MCP 服务" {
		title = "MCP 市场"
	}
	open := func() {
		term := strings.TrimSpace(query)
		core.LoadData(d.Runtime, &results, true, func(ctx context.Context) (*[]marketEntry, error) {
			out, err := readMarket(kind, term)
			if err != nil {
				return nil, errors.New("市场读取失败，点击重试")
			}
			return &out, ctx.Err()
		})
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Width: 560, Dismiss: func() { core.DiscardData(&results) }, FullBody: func(c *ui.Context) {
		if project != nil {
			widgets.KeyValue(c, "安装到项目", dir)
		}
		widgets.Row(c, 50).Gap(8).Children(func() {
			widgets.Flex(widgets.SearchField(c, title+"搜索", &query, "输入关键词，回车搜索")).OnSubmit(open)
			widgets.Button(c, "搜索", true, open)
		})
		if results.Busy {
			widgets.Paragraph(c, "正在查询市场…")
		} else if results.Issue != "" {
			widgets.Button(c, results.Issue, false, open)
		} else if results.Data != nil {
			if len(*results.Data) == 0 {
				widgets.Empty(c, "暂无匹配项目")
				return
			}
			widgets.List(c.Key(results.Data), nil, len(*results.Data), func(i int) {
				item := (*results.Data)[i]
				note := item.note
				if item.have != "" {
					note = "已安装 · " + note
				}
				nativeActionRow(c.Key(i), "", item.title, note, func() {
					switch {
					case item.have != "" && project != nil:
						d.assignMarketSkill(lib, project, item.have, done)
					case item.have != "" && item.skill != nil:
						d.editSkill(item.have, "")
					case item.have != "":
						d.editServer(item.have)
					case item.server != nil && len(item.server.Inputs) > 0:
						d.marketInputs(lib, item)
					default:
						d.reviewMarket(lib, item, nil, dir, done)
					}
				})
			})
		}
	}})
	open()
}

func (d *Library) assignMarketSkill(lib *ResourceLibrary, project *library.Project, name string, done func(string)) {
	for _, row := range lib.Categories["技能"] {
		if row.Name == name {
			d.assignProject(lib, project, "技能", row, done)
			return
		}
	}
	d.Tell("技能已变更，请刷新资源库后重试")
}

func (d *Library) marketInputs(lib *ResourceLibrary, item marketEntry) {
	inputs := item.server.Inputs
	values := make([]string, len(inputs))
	form := &core.Sheet{Back: true, Title: item.title, Submit: "检查并预览"}
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, bundleText(item.server.Description))
		for i, input := range inputs {
			title := widgets.Fallback(input.Label, input.Key)
			if input.Required {
				title += " · 必填"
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
		d.reviewMarket(lib, item, args, "", d.Tell)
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
		targets := lib.resourceAssignments(kind, nil, project != "")
		form := &core.Sheet{Back: true, Title: "安装" + kind, Submit: "确认安装", Body: func(c *ui.Context) {
			widgets.KeyValue(c, item.title, item.note)
			if project != "" {
				widgets.Paragraph(c, project)
			}
			if description != "" {
				widgets.Paragraph(c, bundleText(description))
			}
			if s := item.server; s != nil && s.SignIn {
				widgets.Paragraph(c, "首次使用时由 Agent 打开浏览器登录。")
			}
			bundleFindings(c, report)
			pickAgents(c, targets)
			if len(chosenAgents(targets)) == 0 {
				if project != "" {
					widgets.Paragraph(c, "请选择在此项目中使用技能的 Agent")
				} else {
					widgets.Paragraph(c, "仅添加到资源库")
				}
			}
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
			result, err := library.InstallServer(item.server.ID, values, agents)
			if err != nil {
				return "", errors.New("添加失败，请检查必填项、重复服务和市场来源")
			}
			return changeResult("已添加 MCP 服务", libraryResult(result, nil))
		}, Success: done}
		if item.skill != nil {
			trackSkillDownload(form)
		}
		return form, nil
	})
}
