package resources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Library) OpenResourceImport(lib *ResourceLibrary, kind string) {
	project := d.projectFilter
	if _, err := installProject(lib.projects, project); err != nil {
		d.Tell(err.Error())
		return
	}
	d.importSource(lib, kind, project, d.Tell)
}

func (d *Library) importSource(lib *ResourceLibrary, kind, project string, done func(string)) {
	title := "安装技能"
	if kind == "子 Agent" {
		title = "导入子 Agent"
	} else if project != "" {
		title = "安装项目技能"
	}
	var input string
	form := &core.Sheet{Back: true, Title: title, Submit: "读取来源"}
	browse := func(directory bool) {
		opts := mygo.OpenDialogOptions{Parent: d.Win, Title: "选择来源目录", Directory: directory}
		if !directory {
			opts.Title = "选择子 Agent 文件"
			opts.Filters = []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}
		}
		paths, err := mygo.Dialog.Open(opts)
		if err != nil {
			form.Issue = "无法打开文件选择器"
		} else if len(paths) > 0 {
			input, form.Issue = paths[0], ""
		}
	}
	form.Body = func(c *ui.Context) {
		if project != "" {
			widgets.KeyValue(c, "分配给项目", project)
		}
		if kind == "技能" {
			widgets.LinkRow(c, "技能市场", "推荐技能、skills.sh 和 GitHub 仓库", func() { d.openMarket(lib, kind, project, done) })
		}
		widgets.Input(c, kind+"来源", "GitHub、Git 仓库地址或本机路径", &input).Label(i18n.T("输入资源来源"))
		widgets.Row(c, 54).Gap(8).Children(func() {
			widgets.IconButton(c, "folder", "选择目录", false, func() { browse(true) })
			if kind == "子 Agent" {
				widgets.Button(c, "选择 Markdown 文件", false, func() { browse(false) })
			}
		})
		if kind == "子 Agent" {
			widgets.Paragraph(c, "从 Markdown 文件读取名称、说明和提示词。再次导入时会保留你在资源库中编辑过的版本。")
		} else {
			widgets.Paragraph(c, "读取含 SKILL.md 的目录，再选择技能。通过链接安装的本机技能会同步修改来源文件。")
		}
	}
	form.SubmitLocal = func() {
		source := strings.TrimSpace(input)
		if source == "" {
			form.Issue = "请填写来源或选择本机路径"
			return
		}
		if bundleSourceCredentials(source) {
			form.Issue = "请使用不含凭据的仓库地址，凭据交给 Git 管理"
			return
		}
		form.Issue = ""
		d.readSource(lib, kind, source, project, done)
	}
	d.Host.PromptSheet(form)
}

func (d *Library) readSource(lib *ResourceLibrary, kind, source, project string, done func(string)) {
	prepare := d.Host.Prepare
	if kind == "技能" && !filepath.IsAbs(source) {
		prepare = d.prepareSkillDownload
	}
	prepare("读取来源", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		plan := &sourceImport{kind: kind, source: source, project: project}
		if err := plan.read(ctx); err != nil {
			return nil, err
		}
		return plan.picker(d, lib, done), bundleCurrent(ctx, lib)
	})
}

type sourceImport struct {
	kind, source, project string
	local                 bool
	items                 []sourceItem
	skipped               []string
	models                subagentModels
}

type sourceItem struct {
	row   Resource
	path  string
	scan  *skillscan.Report
	calls []string
	// Includes the parsed prompt, even when only its description is displayed.
	sub           *library.SubagentCandidate
	effort        string
	projectAgents []string
}

func (p *sourceImport) read(ctx context.Context) error {
	if p.kind == "子 Agent" {
		return p.readSubagents(ctx)
	}
	run, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	probe, err := library.ProbeSkillsCtx(run, p.source)
	if err != nil {
		return errors.New("无法读取技能，请检查仓库地址、本机目录和网络连接")
	}
	p.local = probe.Kind == "folder"
	p.source = probe.Source
	var saved map[string]*library.Skill
	if p.project != "" {
		catalog, err := storedLibrary()
		if err != nil {
			return err
		}
		saved = make(map[string]*library.Skill, len(catalog.Skills))
		for _, s := range catalog.Skills {
			saved[s.Name] = s
		}
	}
	for _, item := range probe.Candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := widgets.Fallback(item.As, item.Name)
		status := "新增"
		switch {
		case item.Have && p.project == "":
			p.skipped = append(p.skipped, name+"，资源库已有此名称")
			continue
		case p.project != "" && item.Links:
			p.skipped = append(p.skipped, name+"，关联该来源会替换资源库中的文件，请在全局安装中处理")
			continue
		case item.Have:
			s := saved[name]
			if s == nil {
				return core.ErrChanged
			}
			if p.local && !p.sameFolderSkill(ctx, s, item.Path) {
				p.skipped = append(p.skipped, name+"，本机同名技能来自其他位置，请修改 SKILL.md 中的名称后再导入")
				continue
			}
			if !p.local && (s.Source == nil || s.Source.Kind == "folder") {
				p.skipped = append(p.skipped, name+"，重新关联来源会影响全局，请在项目分配中选择已有技能")
				continue
			}
			if s.OffHere {
				p.skipped = append(p.skipped, name+" 已在本机禁用，请先在技能管理中启用")
				continue
			}
			status = "分配已有技能"
		case item.Links:
			status = "替换并关联来源"
		}
		p.items = append(p.items, sourceItem{
			row:  Resource{Name: name, Note: bundleText(item.Description), group: status},
			path: item.Path, scan: item.Scan, calls: item.Calls,
		})
	}
	for _, left := range probe.Left {
		p.skipped = append(p.skipped, bundleText(left.Path)+"（文件过大）")
	}
	return ctx.Err()
}

func (p *sourceImport) localRoot() (string, error) {
	if filepath.IsAbs(p.source) {
		return p.source, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || !strings.HasPrefix(p.source, "~") {
		return "", core.ErrChanged
	}
	return filepath.Join(home, p.source[1:]), nil
}

// A local probe also marks a different skill with an occupied name as Have.
// Only a matching source or an identical untracked library copy is reusable.
func (p *sourceImport) sameFolderSkill(ctx context.Context, s *library.Skill, path string) bool {
	root, err := p.localRoot()
	if err != nil || !simpleName(s.Name) {
		return false
	}
	from := filepath.Join(root, filepath.FromSlash(path))
	if s.Source != nil {
		if s.Source.Kind != "folder" {
			return false
		}
		a, err := os.Stat(s.Source.Dir)
		if err != nil {
			return false
		}
		b, err := os.Stat(from)
		return err == nil && os.SameFile(a, b)
	}
	a, b := sha256.New(), sha256.New()
	return hashSkillContents(ctx, a, library.SkillPath(s.Name)) == nil &&
		hashSkillContents(ctx, b, from) == nil && bytes.Equal(a.Sum(nil), b.Sum(nil))
}

func (p *sourceImport) picker(d *Library, lib *ResourceLibrary, done func(string)) *core.Sheet {
	existing := make(map[string]projectUse)
	if p.project != "" {
		for _, row := range lib.Categories[p.kind] {
			existing[row.Name] = row.useIn(p.project)
		}
	}
	options := installTargets(lib, p.kind, p.project)
	rows := make([]Resource, len(p.items))
	selected := make([]bool, len(rows))
	for i, item := range p.items {
		rows[i] = item.row
		if item.scan.Warns() > 0 {
			rows[i].group += "（有警告）"
		}
		if item.path != "" && item.path != item.row.Name {
			rows[i].Note = strings.TrimSuffix(bundleText(item.path)+"  "+rows[i].Note, "  ")
		}
	}
	query := ""
	form := &core.Sheet{Back: true, Title: "选择" + p.kind, Submit: "核对所选"}
	form.Body = func(c *ui.Context) {
		if len(p.skipped) > 0 {
			widgets.LinkRow(c, "已跳过", fmt.Sprintf("查看 %d 项及原因", len(p.skipped)), func() {
				d.Host.PromptSheet(&core.Sheet{Back: true, Title: "已跳过", Body: func(c *ui.Context) {
					for _, note := range p.skipped {
						widgets.Paragraph(c, note)
					}
				}})
			})
		}
		if len(rows) == 0 {
			widgets.Empty(c, "此来源没有可添加或更新的"+p.kind)
			return
		}
		pickAgents(c, options)
		installScope(c, p.project, chosenAgents(options))
		if p.kind == "子 Agent" {
			if p.project == "" {
				widgets.Paragraph(c, "分配只对新增项生效，更新时沿用原分配。")
			} else {
				widgets.Paragraph(c, "所选 Agent 追加到当前项目。更新共享定义会同步到已有分配。")
			}
		}
		resourcePicker(c, p.kind, rows, selected, &query, true)
	}
	if len(rows) == 0 {
		return form
	}
	form.SubmitLocal = func() {
		var picked []sourceItem
		for i, on := range selected {
			if on {
				picked = append(picked, p.items[i])
			}
		}
		ids := chosenAgents(options)
		if len(picked) == 0 {
			form.Issue = "请至少选择一个" + p.kind
			return
		}
		if err := checkInstallTargets(lib, p.kind, p.project, ids); err != nil {
			form.Issue = err.Error()
			return
		}
		if p.kind == "子 Agent" {
			if err := p.checkSubagents(picked, ids, p.models); err != nil {
				form.Issue = err.Error()
				return
			}
		}
		for _, item := range picked {
			if err := existing[item.row.Name].checkAgents(item.row.Name, ids); err != nil {
				form.Issue = err.Error()
				return
			}
		}
		form.Issue = ""
		d.Host.Prepare("核对所选", func(ctx context.Context) (*core.Sheet, error) {
			if err := bundleCurrent(ctx, lib); err != nil {
				return nil, err
			}
			files, err := p.fingerprint(ctx, picked)
			if err != nil {
				return nil, err
			}
			return p.preview(lib, picked, ids, files, done), ctx.Err()
		})
	}
	return form
}

func (p *sourceImport) preview(lib *ResourceLibrary, picked []sourceItem, ids []string, files [32]byte, done func(string)) *core.Sheet {
	preview := &core.Sheet{Back: true, Title: "核对所选", Submit: "确认导入", Success: done}
	if slices.ContainsFunc(picked, func(item sourceItem) bool { return item.scan.Warns() > 0 }) {
		preview.Submit = "确认警告并导入"
	}
	preview.Body = func(c *ui.Context) {
		if p.project != "" {
			widgets.KeyValue(c, "分配给项目", p.project)
			widgets.KeyValue(c, "追加分配", strings.Join(ids, "、"))
		} else if p.kind == "技能" || slices.ContainsFunc(picked, func(i sourceItem) bool { return i.sub.State == "" }) {
			installScope(c, "", ids)
		}
		for _, item := range picked {
			widgets.Rule(c)
			widgets.KeyValue(c, item.row.Name, item.row.group)
			if item.sub != nil {
				p.showSubagent(c, item, ids)
			}
			if item.path != "" {
				widgets.Paragraph(c, bundleText(item.path))
			}
			if item.row.Note != "" {
				widgets.Paragraph(c, item.row.Note)
			}
			if len(item.calls) > 0 {
				widgets.Paragraph(c, "调用其他技能  "+bundleText(strings.Join(item.calls, "、")))
			}
			bundleFindings(c, item.scan)
		}
	}
	preview.Apply = func(ctx context.Context) (string, error) {
		return p.apply(ctx, lib, picked, ids, files)
	}
	if p.kind == "技能" && !p.local {
		trackSkillDownload(preview)
	}
	return preview
}

func (p *sourceImport) fingerprint(ctx context.Context, picked []sourceItem) ([32]byte, error) {
	if !p.local || p.kind != "技能" {
		return [32]byte{}, nil
	}
	root, err := p.localRoot()
	if err != nil {
		return [32]byte{}, err
	}
	var paths []string
	for _, item := range picked {
		paths = append(paths, filepath.Join(root, filepath.FromSlash(item.path)))
	}
	return copyFingerprint(ctx, paths)
}

func (p *sourceImport) apply(ctx context.Context, lib *ResourceLibrary, picked []sourceItem, ids []string, files [32]byte) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	if len(picked) == 0 {
		return "", errors.New("请选择要导入的资源")
	}
	if err := checkInstallTargets(lib, p.kind, p.project, ids); err != nil {
		return "", err
	}
	if p.project != "" {
		for _, row := range lib.Categories[p.kind] {
			if slices.ContainsFunc(picked, func(i sourceItem) bool { return i.row.Name == row.Name }) {
				if err := row.useIn(p.project).checkAgents(row.Name, ids); err != nil {
					return "", err
				}
			}
		}
	}
	if p.local || p.kind == "子 Agent" {
		// Recheck the exact selection, including prompt changes and nested
		// skill files. A cached remote subagent probe can also expire.
		fresh := &sourceImport{kind: p.kind, source: p.source, project: p.project}
		if err := fresh.read(ctx); err != nil {
			return "", core.ErrChanged
		}
		byPath := make(map[string]sourceItem, len(fresh.items))
		for _, item := range fresh.items {
			byPath[item.path] = item
		}
		for _, item := range picked {
			if !reflect.DeepEqual(item, byPath[item.path]) {
				return "", errors.New("所选来源已变更，请重新读取后再导入")
			}
		}
		if p.kind == "子 Agent" {
			if err := p.checkSubagents(picked, ids, fresh.models); err != nil {
				return "", err
			}
			if err := checkSubagentFiles(picked); err != nil {
				return "", err
			}
		}
		current, err := p.fingerprint(ctx, picked)
		if err != nil || files != current {
			return "", core.ErrChanged
		}
	}
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	var paths []string
	for _, item := range picked {
		paths = append(paths, item.path)
	}
	var res *library.Result
	var err error
	if p.kind == "技能" {
		run, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		res, err = library.InstallSkillsSeen(run, p.source, paths, p.project, ids, "")
	} else {
		global := ids
		if p.project != "" {
			global = []string{}
		}
		res, err = library.ImportSubagentsSeen(p.source, paths, global, "")
	}
	var unseen *library.UnseenError
	if errors.As(err, &unseen) {
		return "", errors.New("来源的扫描警告已变更，请重新读取并确认")
	}
	if res == nil {
		return "", errors.New("导入失败，请检查来源、文件权限和同名资源")
	}
	if err != nil {
		return "资源已保存，请在资源库中核对分配和同步结果", nil
	}
	if res.Subagents != nil {
		return p.finishSubagents(res, picked, ids), nil
	}
	if len(res.Problems) > 0 {
		return "资源已保存，部分同步未完成，请检查「同步分配」", nil
	}
	return fmt.Sprintf("新增 %d 个技能，关联 %d 个，已有 %d 个，跳过 %d 个", len(res.Installed), len(res.Linked), len(res.Had), len(res.Skipped)), nil
}
