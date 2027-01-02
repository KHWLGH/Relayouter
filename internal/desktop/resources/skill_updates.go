package resources

import (
	"bytes"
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
	c.URL, c.Error, c.Message = "", "", bundleText(c.Message)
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := library.Dir()
	data, err := libraryBytes()
	if err != nil {
		return nil, err
	}
	before, err := decodeLibrary(data)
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
	// Take the catalog lock only for the engine's snapshot and metadata
	// commit. A slow repository must not block other Library operations.
	guard := func() (func(), error) {
		trashMu.Lock()
		current, err := libraryBytes()
		if err == nil && (dir != library.Dir() || !bytes.Equal(data, current)) {
			err = core.ErrChanged
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			trashMu.Unlock()
			return nil, err
		}
		return trashMu.Unlock, nil
	}
	// Linked folders alone can have new siblings. Do not use
	// CheckSkillsUpdating, which may also install updates.
	results, err := scanSkills(ctx, guard)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, core.ErrChanged) {
		return nil, err
	}
	if err != nil {
		return nil, errors.New("检查技能更新失败，请检查资源库和网络")
	}
	trashMu.Lock()
	defer trashMu.Unlock()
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
	lib              *ResourceLibrary
	checks           []skillCheck
	offers           []library.NewSkill
	batch, all, gone skillBatch
	checked          bool
}

// Both list scopes start with the same retrievable sources. Never infer an
// available update from a check of a different installation or revision.
func (r *skillUpdateReport) matchChecks(saved *library.Library, skills []library.SkillView, checks []skillCheck) {
	versions := make(map[string][32]byte)
	for _, s := range saved.Skills {
		if validSkillSource(s) && s.Bundle == "" && s.Gone == "" {
			versions[s.Name] = skillVersion(s)
		}
	}
	current := make(map[string]skillCheck)
	dir := library.Dir()
	for _, v := range checks {
		version, ok := versions[v.check.Name]
		if ok && v.dir == dir && version == v.version {
			current[v.check.Name] = v
		}
	}
	review := make(map[string]bool)
	for _, s := range skills {
		if s.Edited || s.Gone != "" || s.Check != nil && s.Check.Held != nil {
			review[s.Name] = true
		}
	}
	for _, batch := range managedSkillBatches(r.lib, saved, current) {
		switch batch.action {
		case skillGone:
			r.gone = batch
		case skillUpdate:
			r.all = batch
			r.all.rows = nil
			r.batch = skillBatch{action: skillUpdate, note: "仅更新已检查到新版本的所选技能。本地改动或新增警告需逐项确认。"}
			for _, row := range batch.rows {
				if _, ok := versions[row.Name]; !ok {
					continue
				}
				v, checked := current[row.Name]
				if checked {
					r.checks = append(r.checks, v)
				}
				if review[row.Name] || v.check.Held != nil || v.blocked != "" || v.replace || v.check.Status == "gone" {
					continue
				}
				if v.canUpdate() {
					if v.check.Commit != "" {
						row.Note += "  来源版本 " + shortCommit(v.check.Commit)
					}
					r.batch.rows = append(r.batch.rows, row)
				}
				r.all.rows = append(r.all.rows, row)
			}
		}
	}
}

func (d *Library) skillUpdateList(focus string, checked bool) {
	checks := slices.Clone(d.skillChecks)
	d.Host.Prepare("技能更新", func(ctx context.Context) (*core.Sheet, error) {
		return d.readSkillUpdates(ctx, focus, checks, checked)
	})
}

func (d *Library) readSkillUpdates(ctx context.Context, focus string, checks []skillCheck, checked bool) (*core.Sheet, error) {
	lib, err := ReadLibrary(ctx)
	if err != nil {
		return nil, err
	}
	report, err := lib.skillUpdateReport(ctx, checks)
	if err != nil {
		return nil, err
	}
	report.checked = checked
	return d.skillUpdateSheet(focus, report), ctx.Err()
}

// A filesystem read (for example a linked network folder) can outlive
// cancellation. Bound the wait in the panel and allow only one active scan.
var skillScanSlot = make(chan struct{}, 1)

func (d *Library) runSkillCheck(ctx context.Context, focus string) (*core.Sheet, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case skillScanSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, skillCheckError(ctx)
	}
	var sheet *core.Sheet
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { <-skillScanSlot }()
		var checks []skillCheck
		checks, err = checkSkillUpdates(ctx)
		if err != nil {
			return
		}
		for _, v := range checks {
			if v.check.Name == focus {
				sheet = d.skillUpdateDetail(v)
				break
			}
		}
		if sheet == nil {
			sheet, err = d.readSkillUpdates(ctx, "", checks, true)
		}
		if err == nil {
			// Only the active panel's UI callback may publish a report.
			sheet.Opened = func() {
				sheet.Opened = nil
				d.skillChecks = checks
				d.refreshLibrary()
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, skillCheckError(ctx)
	case <-done:
		if ctx.Err() != nil {
			return nil, skillCheckError(ctx)
		}
		return sheet, err
	}
}

func skillCheckError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("检查技能更新超时，请检查网络和来源后重试")
	}
	return ctx.Err()
}

func (d *Library) skillUpdateSheet(focus string, report *skillUpdateReport) *core.Sheet {
	query, submit := "", "开始检查"
	scope := "有更新"
	var auto []library.NewSkill
	if report != nil {
		if report.checked {
			submit = "重新检查"
		}
		auto = automaticOffers(report.offers)
	}
	return &core.Sheet{Title: "技能更新", Back: true, Submit: submit, Body: func(c *ui.Context) {
		if report == nil || !report.checked {
			widgets.Paragraph(c, "检查 GitHub 和 Git 技能的版本，以及同仓库或已链接目录中的新增技能。检查后可选择更新、添加或忽略。")
		}
		if report == nil {
			return
		}
		lib, batch := report.lib, report.batch
		widgets.ChoiceBar(c, "更新范围", scope, widgets.Values([]string{"有更新", "全部可重取"}), false, func(value string) { scope = value })
		if scope == "全部可重取" {
			batch = report.all
		}
		if len(batch.rows)+len(auto) > 0 {
			note := fmt.Sprintf("%d 个可选技能  %d 个可随更新添加", len(batch.rows), len(auto))
			widgets.LinkRow(c, skillUpdate, note, func() {
				d.Host.PromptSheet(d.skillBatchSheet(lib, batch, auto, lib.applyManagedSkills))
			})
		}
		d.skillOfferActions(c, lib, report.offers)
		if len(report.gone.rows) > 0 {
			widgets.LinkRow(c, skillGone, fmt.Sprintf("%d 个技能，可保留本地版或移入回收站", len(report.gone.rows)), func() {
				d.Host.PromptSheet(d.skillBatchSheet(lib, report.gone, nil, lib.applyManagedSkills))
			})
		}
		var visible []skillCheck
		unconfirmed := false
		for _, v := range report.checks {
			if scope == "全部可重取" || v.check.Status == "update" {
				visible = append(visible, v)
			} else if v.check.Status == "unknown" {
				unconfirmed = true
			}
		}
		if unconfirmed {
			widgets.Paragraph(c, "部分技能未能确认版本。切换到「全部可重取」可查看检查状态。")
		}
		if len(visible) == 0 && len(batch.rows) == 0 {
			if !unconfirmed && report.checked && len(report.offers) == 0 {
				if scope == "有更新" && len(report.all.rows)+len(report.checks) > 0 {
					widgets.Empty(c, "没有已确认的更新，可切换到全部可重取来源")
				} else {
					widgets.Empty(c, "没有可重取的技能来源")
				}
			}
			return
		}
		widgets.SearchField(c, "筛选技能更新", &query, "搜索技能或检查状态").FillWidth()
		shown := map[string]bool{}
		for _, v := range visible {
			e := v.check
			shown[e.Name] = true
			if !widgets.Matches(query, e.Name, v.status(), e.Message) {
				continue
			}
			note := v.status()
			if e.Message != "" {
				note += "  " + e.Message
			}
			widgets.LinkRow(c.Key(e.Name), e.Name, note, func() { d.showSkillUpdate(v) })
		}
		for _, row := range batch.rows {
			if !shown[row.Name] && widgets.Matches(query, row.Name, row.Note) {
				widgets.KeyValue(c, row.Name, "尚未检查  "+row.Note)
			}
		}
	}, SubmitLocal: func() {
		// Replace the old report so retries never stack stale results.
		d.Host.PromptSheet(nil)
		d.Host.PrepareWithProgress("技能更新", func(c *ui.Context) {
			widgets.Pending(c, "正在检查技能更新…")
		}, func(ctx context.Context) (*core.Sheet, error) {
			return d.runSkillCheck(ctx, focus)
		})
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
	d.Host.PromptSheet(d.skillUpdateDetail(v))
}

func (d *Library) skillUpdateDetail(v skillCheck) *core.Sheet {
	e := v.check
	s := &core.Sheet{Title: "技能更新  " + e.Name, Back: true, Body: func(c *ui.Context) {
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
			widgets.SectionLabel(c, "新增警告")
			bundleFindings(c, h.Report)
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
	return s
}

func (v skillCheck) update(ctx context.Context) (string, *skillCheck, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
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
