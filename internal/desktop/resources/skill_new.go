package resources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

const (
	skillAddNew    = "添加新技能"
	skillIgnoreNew = "忽略新技能"
)

// NewSkills belongs to Magpie's last check, not library.json. Read it only
// for the update workflow. Glance can repair links, so check the revision
// on both sides and keep only the skill data in the form.
func (lib *ResourceLibrary) skillUpdateReport(ctx context.Context, checks []skillCheck) (*skillUpdateReport, error) {
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return nil, err
	}
	report := &skillUpdateReport{lib: lib, batch: skillBatch{
		action: skillUpdate,
		note:   "勾选需要更新的技能。遇到本地改动或新增警告时，需逐项确认。",
	}}
	if !slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool {
		return remoteSkill(s) || s.Source != nil && s.Source.Kind == "folder"
	}) {
		return report, nil
	}
	view, err := library.Glance(nil)
	if err != nil {
		return nil, errors.New("无法读取新增技能，请刷新资源库后重新检查")
	}
	if _, err := lib.current(); err != nil {
		return nil, err
	}
	if view.Dir != library.Dir() {
		return nil, core.ErrChanged
	}
	report.offers = view.NewSkills
	if len(checks) > 0 {
		report.matchChecks(saved, view.Skills, checks)
	}
	return report, ctx.Err()
}

func (d *Library) openSkillOffers(lib *ResourceLibrary, batch skillBatch) {
	title := widgets.Fallback(batch.action, "同仓库新增技能")
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		report, err := lib.skillUpdateReport(ctx, nil)
		if err != nil {
			return nil, err
		}
		offers := report.offers
		if batch.action == skillUpdate {
			return d.skillBatchSheet(lib, batch, automaticOffers(offers), lib.applyManagedSkills), nil
		}
		return &core.Sheet{Title: title, Back: true, Body: func(c *ui.Context) {
			if len(offers) == 0 {
				widgets.Empty(c, "上次检查没有待处理的新增技能")
			}
			d.skillOfferActions(c, lib, offers)
			widgets.LinkRow(c, "检查更新", "重新检查仓库与已链接的目录", func() { d.skillUpdateList("", false) })
		}}, nil
	})
}

func automaticOffers(offers []library.NewSkill) []library.NewSkill {
	var auto []library.NewSkill
	for _, n := range offers {
		if n.Auto && n.Scan == nil {
			auto = append(auto, n)
		}
	}
	return auto
}

func (d *Library) skillOfferActions(c *ui.Context, lib *ResourceLibrary, offers []library.NewSkill) {
	if len(offers) == 0 {
		return
	}
	widgets.SectionLabel(c, fmt.Sprintf("同仓库或目录新增 · %d 个技能", len(offers)))
	for _, batch := range []skillBatch{
		{action: skillAddNew, note: "添加到资源库，沿用同一来源其他技能的 Agent 分配。"},
		{action: skillIgnoreNew, note: "以后检查时跳过所选来源中的这些技能。"},
	} {
		widgets.LinkRow(c, batch.action, batch.note, func() {
			d.Host.PromptSheet(d.skillBatchSheet(lib, batch, offers, lib.applyManagedSkills))
		})
	}
}

// IDs and From may include Git credentials or absolute local paths. Keep
// them out of the visible labels, widget keys, errors and operation reports.
func skillOfferSource(n library.NewSkill) string {
	label := "Git"
	switch n.Kind {
	case "git":
		// Show the project, omitting URL credentials, parameters and local paths.
		if u, err := url.Parse(n.Repo); err == nil && u.Hostname() != "" && u.Scheme != "file" {
			label += " · " + u.Hostname() + strings.TrimSuffix(u.EscapedPath(), ".git")
		}
	case "github":
		owner, repo, ok := strings.Cut(n.Repo, "/")
		if ok && simpleName(owner) && simpleName(repo) && !strings.Contains(n.Repo, "@") {
			label = n.Repo
		} else {
			label = "GitHub"
		}
	case "folder":
		label = "本地目录 · " + filepath.Base(n.Repo)
	}
	if n.Ref != "" {
		label += " @ " + n.Ref
	}
	if n.Path != "" {
		label += " · " + n.Path
	}
	return bundleText(label)
}

func skillOfferRows(offers []library.NewSkill) []Resource {
	count := map[string]int{}
	for _, n := range offers {
		count[n.Name]++
	}
	rows := make([]Resource, len(offers))
	for i, n := range offers {
		name := n.Name
		if count[name] > 1 {
			name += fmt.Sprintf(" · 来源 %d", i+1)
		}
		row := Resource{Name: name, Note: skillOfferSource(n)}
		if n.Scan != nil {
			row.group = bundleScanSummary(n.Scan)
		} else if n.Auto {
			row.group = "可随更新添加"
		}
		if n.FrontmatterError != "" {
			row.Note += " · 技能头信息有误"
		}
		if n.DisplayName != "" && n.DisplayName != n.Name {
			row.Note += " · " + bundleText(n.DisplayName)
		}
		if n.Description != "" {
			row.Note += " · " + bundleText(n.Description)
		}
		rows[i] = row
	}
	return rows
}

func previewSkillOffers(c *ui.Context, offers []library.NewSkill, ignore bool) {
	if len(offers) == 0 {
		return
	}
	if ignore {
		widgets.SectionLabel(c, fmt.Sprintf("忽略 %d 个新增技能", len(offers)))
		widgets.Paragraph(c, "以后检查时将跳过所选来源中的这些技能。")
	} else {
		widgets.SectionLabel(c, fmt.Sprintf("添加 %d 个新增技能", len(offers)))
	}
	for _, n := range offers {
		widgets.Rule(c)
		widgets.KeyValue(c, n.Name, skillOfferSource(n))
		if ignore {
			continue
		}
		widgets.KeyValue(c, "分配给", widgets.Fallback(strings.Join(n.Agents, "、"), "仅加入资源库"))
		if n.FrontmatterError != "" {
			widgets.Paragraph(c, "技能头信息有误，请核对来源。")
		} else if n.Description != "" {
			widgets.Paragraph(c, bundleText(n.Description))
		}
		bundleFindings(c, n.Scan)
	}
}

// The same display name may occur in several repositories. Check the
// exact ID, assignment, provenance, auto eligibility and warning report
// again: a background check can change these without a catalog write.
func selectedOfferIDs(current, selected []library.NewSkill, withUpdates bool) ([]string, error) {
	byID := make(map[string]*library.NewSkill, len(current))
	for i, n := range current {
		if _, duplicate := byID[n.ID]; duplicate {
			byID[n.ID] = nil
		} else {
			byID[n.ID] = &current[i]
		}
	}
	ids := make([]string, 0, len(selected))
	for _, n := range selected {
		fresh := byID[n.ID]
		if fresh == nil || n.ID == "" || !simpleName(n.Name) || !reflect.DeepEqual(n, *fresh) ||
			withUpdates && (!n.Auto || n.Scan != nil) {
			return nil, core.ErrChanged
		}
		ids = append(ids, n.ID)
		delete(byID, n.ID)
	}
	return ids, nil
}

// Called under trashMu. A named update takes only explicitly selected
// whole-folder additions. Standalone Add also handles partial folders.
func (lib *ResourceLibrary) applySkillUpdates(ctx context.Context, action string, names []string, selected []library.NewSkill) (string, error) {
	var ids []string
	if len(selected) > 0 {
		report, err := lib.skillUpdateReport(ctx, nil)
		if err != nil {
			return "", err
		}
		ids, err = selectedOfferIDs(report.offers, selected, action == skillUpdate)
		if err != nil {
			return "", err
		}
	}
	if _, err := lib.current(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if action == skillIgnoreNew {
		if err := library.IgnoreNewSkills(ids); err != nil {
			return "", errors.New("忽略失败，请重新检查新增技能")
		}
		var ignored []string
		for _, n := range selected {
			ignored = append(ignored, n.Name)
		}
		return fmt.Sprintf("已忽略 %d 个新增技能　%s", len(ids), strings.Join(ignored, "、")), nil
	}
	if len(names) == 0 {
		res, err := library.AddNewSkills(ids)
		return skillOperationResult(skillAddNew, nil, res, err)
	}
	res, err := library.UpdateSomeSkillsAdding(names, ids)
	return skillOperationResult(skillUpdate, names, res, err)
}
