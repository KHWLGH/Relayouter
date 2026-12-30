package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type skillCheck struct {
	check                   library.SkillCheck
	dir, installed, blocked string
	version                 [32]byte
	replace                 bool
}

func remoteSkill(s *library.Skill) bool {
	return s.Source != nil && (s.Source.Kind == "github" || s.Source.Kind == "git")
}

func validSkillSource(s *library.Skill) bool {
	return remoteSkill(s) && simpleName(s.Name) && s.Source.Repo != "" &&
		(s.Source.Path == "" || filepath.IsLocal(filepath.FromSlash(s.Source.Path)))
}

func skillVersion(s *library.Skill) [32]byte {
	// Magpie normalizes null assignments to [] on any catalog save.
	snapshot := *s
	if snapshot.Agents == nil {
		snapshot.Agents = []string{}
	}
	data, _ := json.Marshal(snapshot)
	return sha256.Sum256(data)
}

func checkedSkill(s *library.Skill, c library.SkillCheck) skillCheck {
	// Source URLs and git diagnostics can contain credentials.
	c.URL, c.Error, c.Message = "", "", redact.Scrub(c.Message)
	v := skillCheck{check: c, dir: library.Dir(), installed: s.Commit, version: skillVersion(s)}
	switch {
	case s.Bundle != "":
		v.blocked = "请在插件管理中更新所属插件。"
	case linkedSkill(s.Name):
		v.blocked = "该技能链接到外部目录，请在来源处更新。"
	}
	return v
}

func (v skillCheck) status() string {
	switch v.check.Status {
	case "update":
		if v.check.Held != nil {
			return "更新有新警告"
		}
		return "有更新"
	case "current":
		return "已是最新"
	case "gone":
		return "来源已移除"
	}
	if v.check.Limited != nil {
		return "检查受限"
	}
	return "未能确认"
}

func checkSkillUpdates(ctx context.Context) ([]skillCheck, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	dir := library.Dir()
	before, err := storedLibrary()
	if err != nil {
		return nil, err
	}
	sources := map[string]library.Source{}
	for _, s := range before.Skills {
		if !remoteSkill(s) {
			continue
		}
		if !validSkillSource(s) {
			return nil, errors.New("技能名称或仓库子目录无效，请检查来源")
		}
		sources[s.Name] = *s.Source
	}
	// A catalog of linked folders alone can also have new siblings.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// CheckSkillsUpdating would also install updates under auto-update.
	results, err := library.CheckSkills()
	if err != nil {
		return nil, errors.New("检查技能更新失败，请检查资源库和网络")
	}
	after, err := storedLibrary()
	if err != nil {
		return nil, err
	}
	current := map[string]*library.Skill{}
	for _, s := range after.Skills {
		current[s.Name] = s
	}
	checks := make([]skillCheck, 0, len(results))
	for _, c := range results {
		s := current[c.Name]
		if s == nil || !remoteSkill(s) || sources[c.Name] != *s.Source || library.Dir() != dir {
			return nil, core.ErrChanged
		}
		checks = append(checks, checkedSkill(s, c))
	}
	slices.SortStableFunc(checks, func(a, b skillCheck) int {
		if (a.check.Status == "update") == (b.check.Status == "update") {
			return 0
		}
		if a.check.Status == "update" {
			return -1
		}
		return 1
	})
	return checks, ctx.Err()
}

// CheckSkillUpdates checks only on explicit submission. The previous report
// stays available when returning from one skill's details.
func (d *Library) CheckSkillUpdates() { d.skillUpdateList("", d.skillChecks != nil) }

type skillUpdateReport struct {
	lib    *ResourceLibrary
	checks []skillCheck
	offers []library.NewSkill
	batch  skillBatch
}

// The check result is cached across dialogs. As in Magpie's update
// selection, edited versions and warnings need individual review.
func (r *skillUpdateReport) matchChecks(saved *library.Library, skills []library.SkillView, checks []skillCheck) {
	versions := make(map[string][32]byte)
	for _, s := range saved.Skills {
		if validSkillSource(s) {
			versions[s.Name] = skillVersion(s)
		}
	}
	eligible := make(map[string]skillCheck)
	dir := library.Dir()
	for _, v := range checks {
		if v.dir != dir || versions[v.check.Name] != v.version {
			continue
		}
		r.checks = append(r.checks, v)
		if v.canUpdate() && v.check.Held == nil && !v.replace {
			eligible[v.check.Name] = v
		}
	}
	for _, s := range skills {
		if s.Edited || s.Gone != "" || s.Check != nil && s.Check.Held != nil {
			delete(eligible, s.Name)
		}
	}
	for _, row := range r.lib.Categories["技能"] {
		if v, ok := eligible[row.Name]; ok && !row.external && row.bundle == "" {
			row.Note = "来源版本 " + shortCommit(v.check.Commit)
			r.batch.rows = append(r.batch.rows, row)
		}
	}
}

func (d *Library) skillUpdateList(focus string, checked bool) {
	if !checked {
		d.Host.PromptSheet(d.skillUpdateSheet(focus, nil))
		return
	}
	checks := slices.Clone(d.skillChecks)
	d.Host.Prepare("检查技能更新", func(ctx context.Context) (*core.Sheet, error) {
		lib, err := ReadLibrary(ctx)
		if err != nil {
			return nil, err
		}
		report, err := lib.skillUpdateReport(ctx, checks)
		if err != nil {
			return nil, err
		}
		return d.skillUpdateSheet("", report), ctx.Err()
	})
}

func (d *Library) skillUpdateSheet(focus string, report *skillUpdateReport) *core.Sheet {
	query, submit := "", "开始检查"
	var auto []library.NewSkill
	if report != nil {
		submit = "重新检查"
		auto = automaticOffers(report.offers)
	}
	var results []skillCheck
	return &core.Sheet{Title: "检查技能更新", Back: true, Submit: submit, Body: func(c *ui.Context) {
		if report == nil {
			widgets.Paragraph(c, "检查 GitHub 和 Git 技能的版本，以及同仓库或已链接目录中的新增技能。检查后可选择更新、添加或忽略。")
			return
		}
		lib, batch := report.lib, report.batch
		d.skillOfferActions(c, lib, report.offers)
		if len(batch.rows)+len(auto) > 0 {
			note := fmt.Sprintf("%d 个更新 · %d 个可随更新添加", len(batch.rows), len(auto))
			widgets.LinkRow(c, skillUpdate, note, func() {
				d.Host.PromptSheet(d.skillBatchSheet(lib, batch, auto, lib.applyManagedSkills))
			})
		}
		if len(report.checks) == 0 {
			if len(report.offers) == 0 {
				widgets.Empty(c, "没有可检查的远程技能或待处理的新增技能")
			}
			return
		}
		widgets.SearchField(c, "筛选技能更新", &query, "搜索技能或检查状态").FillWidth()
		for _, v := range report.checks {
			e := v.check
			if !widgets.Matches(query, e.Name, v.status(), e.Message) {
				continue
			}
			note := v.status()
			if e.Message != "" {
				note += " · " + e.Message
			}
			widgets.LinkRow(c.Key(e.Name), e.Name, note, func() { d.showSkillUpdate(v) })
		}
	}, Apply: func(ctx context.Context) (string, error) {
		var err error
		results, err = checkSkillUpdates(ctx)
		return "", err
	}, Success: func(string) {
		d.skillChecks = results
		for _, v := range results {
			if v.check.Name == focus {
				d.showSkillUpdate(v)
				return
			}
		}
		d.skillUpdateList("", true)
	}}
}

func (d *Library) viewSkillUpdate(name string) {
	for _, v := range d.skillChecks {
		if v.check.Name == name {
			d.showSkillUpdate(v)
			return
		}
	}
	d.skillUpdateList(name, false)
}

func shortCommit(s string) string { return s[:min(9, len(s))] }

// Only a complete report can be acknowledged. Magpie rechecks Seen when
// fetching again, so a different set of warnings needs another review.
func (v skillCheck) canUpdate() bool {
	if v.blocked != "" || v.check.Status != "update" {
		return false
	}
	h := v.check.Held
	return h == nil || h.Name == v.check.Name && h.Seen != "" && h.Report != nil && h.Report.More == 0 && len(h.Report.Findings) > 0
}

func (d *Library) showSkillUpdate(v skillCheck) {
	e := v.check
	s := &core.Sheet{Title: "技能更新 · " + e.Name, Back: true, Body: func(c *ui.Context) {
		widgets.Row(c, 38).Gap(8).Children(func() {
			widgets.Button(c, "检查结果", false, d.CheckSkillUpdates)
			widgets.Button(c, "导出本地版", false, func() { d.exportSkill(e.Name) })
		})
		widgets.KeyValue(c, "检查结果", v.status())
		if v.installed != "" {
			widgets.KeyValue(c, "本机版本", shortCommit(v.installed))
		}
		if e.Commit != "" {
			widgets.KeyValue(c, "来源版本", shortCommit(e.Commit))
		}
		if e.Date != "" {
			widgets.KeyValue(c, "提交时间", e.Date)
		}
		if e.Message != "" {
			widgets.Paragraph(c, e.Message)
		}
		if v.blocked != "" {
			widgets.Paragraph(c, v.blocked)
			return
		}
		if e.Status != "update" {
			return
		}
		if v.replace {
			widgets.Paragraph(c, "检测到本地改动。继续将用来源版本替换，Magpie 会把改动版移到备份。")
		} else {
			widgets.Paragraph(c, "更新会重新获取来源的最新版本，并同步使用这项技能的 Agent 和项目。")
		}
		if h := e.Held; h != nil {
			widgets.SectionLabel(c, "新增扫描警告")
			if h.Report != nil {
				for _, f := range h.Report.Findings {
					widgets.Paragraph(c, redact.Scrub(fmt.Sprintf("%s · %s 第 %d 行\n%s", f.Kind, f.File, f.Line, f.Text)))
				}
			}
			if !v.canUpdate() {
				widgets.Paragraph(c, "警告报告不完整，已暂停更新。")
			}
		}
	}}
	if v.canUpdate() {
		s.Submit = "更新技能"
		if v.replace {
			s.Submit = "备份后替换"
		}
		if e.Held != nil {
			s.Submit = "确认警告并更新"
		}
		var next *skillCheck
		s.Apply = func(ctx context.Context) (string, error) {
			msg, review, err := v.update(ctx)
			next = review
			return msg, err
		}
		s.Success = func(msg string) {
			if next != nil {
				d.showSkillUpdate(*next)
				return
			}
			d.skillChecks = slices.DeleteFunc(d.skillChecks, func(c skillCheck) bool { return c.check.Name == e.Name })
			if len(d.skillChecks) == 0 {
				d.skillChecks = nil
			}
			d.Tell(msg)
		}
	}
	d.Host.PromptSheet(s)
}

func (v skillCheck) update(ctx context.Context) (string, *skillCheck, error) {
	name := v.check.Name
	if !v.canUpdate() || !simpleName(name) || v.dir != library.Dir() || linkedSkill(name) {
		return "", nil, core.ErrChanged
	}
	saved, err := storedLibrary()
	if err != nil {
		return "", nil, err
	}
	if !slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool {
		return s.Name == name && validSkillSource(s) && s.Bundle == "" && skillVersion(s) == v.version
	}) {
		return "", nil, core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	seen := ""
	if h := v.check.Held; h != nil {
		seen = h.Seen
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	res, err := library.UpdateSkillSeenCtx(ctx, name, v.replace, seen)
	return v.updated(res, err)
}

func (v skillCheck) updated(res *library.Result, err error) (string, *skillCheck, error) {
	var edited *library.EditedError
	var warned *library.WarnedError
	var gone *library.GoneError
	switch {
	case errors.As(err, &edited):
		v.replace = true
		return "", &v, nil
	case errors.As(err, &warned):
		v.check.Held = &warned.HeldUpdate
		return "", &v, nil
	case errors.As(err, &gone):
		return "来源已移除该技能，已保留本地版", nil, nil
	case err != nil:
		return "", nil, errors.New("更新未完成，请检查来源和本地文件后重新检查更新")
	}
	message := "已更新 " + v.check.Name
	if res != nil && slices.Contains(res.Current, v.check.Name) {
		message = "技能已是最新"
	}
	msg, err := changeResult(message, libraryResult(res, nil))
	return msg, nil, err
}
