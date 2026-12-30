package resources

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type dependencyPreview struct {
	plan   *dependencyPlan
	dir    string
	change dependencyChange
	files  dependencyFiles
	held   []library.HeldUpdate
}

type dependencyFiles struct {
	version [32]byte
	scans   map[string]*skillscan.Report
}

func (d *Library) previewDependency(lib *ResourceLibrary, preview dependencyPreview) {
	d.Host.Prepare(preview.change.verb(), func(ctx context.Context) (*core.Sheet, error) {
		files, err := preview.check(ctx, lib)
		if err != nil {
			return nil, err
		}
		preview.files = files
		return d.confirmDependency(lib, preview), nil
	})
}

// A skill can be edited or a project directory replaced without a change
// to library.json. Check before probing a folder and again before writing.
func (v dependencyPreview) check(ctx context.Context, lib *ResourceLibrary) (dependencyFiles, error) {
	fresh, err := v.plan.dependencyRequest.read(ctx, lib)
	if err != nil {
		return dependencyFiles{}, err
	}
	i := slices.IndexFunc(fresh.scopes, func(scope dependencyScope) bool { return scope.dir == v.dir })
	if i < 0 || !reflect.DeepEqual(fresh, v.plan) || !slices.ContainsFunc(fresh.scopes[i].changes, func(change dependencyChange) bool {
		return reflect.DeepEqual(change, v.change)
	}) {
		return dependencyFiles{}, core.ErrChanged
	}
	files, err := v.localFiles(ctx)
	if err != nil {
		return files, err
	}
	return files, bundleCurrent(ctx, lib)
}

// Local installations re-probe the folder. Bind the preview both to the
// candidate names at the selected paths and to the contents being linked.
func (v dependencyPreview) localFiles(ctx context.Context) (dependencyFiles, error) {
	var files dependencyFiles
	if v.change.give != "" {
		version, err := copyFingerprint(ctx, []string{library.SkillPath(v.change.give)})
		if err != nil {
			return files, core.ErrChanged
		}
		return dependencyFiles{version: version}, ctx.Err()
	}
	src := v.plan.source
	if src.Kind != "folder" {
		return files, nil
	}
	probe, err := library.ProbeSkillsCtx(ctx, src.Dir)
	if err != nil || probe.Kind != "folder" {
		return files, core.ErrChanged
	}
	files.scans = make(map[string]*skillscan.Report)
	var paths []string
	for _, call := range v.change.add {
		i := slices.IndexFunc(probe.Candidates, func(c library.Candidate) bool {
			return c.Name == call.Name && c.Path == call.Path && !c.Have && !c.Links && c.As == ""
		})
		if i < 0 {
			return files, core.ErrChanged
		}
		files.scans[call.Name] = probe.Candidates[i].Scan
		paths = append(paths, filepath.Join(src.Dir, filepath.FromSlash(call.Path)))
	}
	files.version, err = copyFingerprint(ctx, paths)
	if err != nil {
		return files, core.ErrChanged
	}
	return files, ctx.Err()
}

func (d *Library) confirmDependency(lib *ResourceLibrary, v dependencyPreview) *core.Sheet {
	change := v.change
	form := &core.Sheet{Title: change.verb(), Back: true, Submit: "确认" + change.verb()}
	if len(v.held) > 0 || slices.ContainsFunc(change.add, func(c library.SkillCall) bool { return v.files.scans[c.Name].Warns() > 0 }) {
		form.Submit = "确认警告并添加"
	}
	form.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "调用方", v.plan.name)
		widgets.Paragraph(c, widgets.Fallback(v.dir, "全局分配"))
		widgets.KeyValue(c, "新增分配", change.targets())
		if change.give != "" {
			widgets.KeyValue(c, "已有技能", change.give)
		} else {
			if v.plan.source.Kind == "folder" {
				widgets.Paragraph(c, "从原导入目录链接以下技能。编辑链接会修改来源文件。")
			} else {
				widgets.Paragraph(c, "从调用方的原仓库安装以下技能。")
			}
			for _, call := range change.add {
				widgets.Paragraph(c, call.Name+" · "+bundleText(widgets.Fallback(call.Path, "根目录")))
				bundleFindings(c, v.files.scans[call.Name])
			}
		}
		widgets.Paragraph(c, syncScope("技能")+"共用技能目录的 Agent 可能同时读到这些技能。")
		for _, h := range v.held {
			widgets.SectionLabel(c, "扫描警告 · "+h.Name)
			bundleFindings(c, h.Report)
		}
	}
	var review []library.HeldUpdate
	form.Apply = func(ctx context.Context) (string, error) {
		message, next, err := v.apply(ctx, lib)
		review = next
		return message, err
	}
	if len(change.add) > 0 && v.plan.source.Kind != "folder" {
		trackSkillDownload(form)
	}
	form.Success = func(message string) {
		if len(review) > 0 {
			next := v
			next.held = review
			d.Host.PromptSheet(d.confirmDependency(lib, next))
			return
		}
		d.skillChecks = nil
		d.reopen(lib, "技能依赖", func(ctx context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
			return d.dependencySheet(ctx, fresh, v.plan.dependencyRequest)
		})(message)
	}
	return form
}

func (v dependencyPreview) apply(ctx context.Context, lib *ResourceLibrary) (string, []library.HeldUpdate, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	files, err := v.check(ctx, lib)
	if err != nil {
		return "", nil, err
	}
	if !reflect.DeepEqual(files, v.files) {
		return "", nil, core.ErrChanged
	}
	change := v.change
	var result *library.Result
	switch {
	case len(change.add) > 0:
		run, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if v.plan.source.Anonymous {
			run = library.Anonymous(run)
		}
		seen := (&library.UnseenError{Held: v.held}).Seen()
		if change.inherit {
			result, err = library.AddSkillCallsSeen(run, v.plan.name, seen)
		} else {
			// AddSkillCallsSeen always inherits ALL global agents. A
			// project or Agent filter must use the exact selected grant.
			result, err = library.InstallSkillsSeen(run, v.plan.source.String(), []string{change.add[0].Path}, v.dir, change.agents, seen)
		}
		var unseen *library.UnseenError
		if errors.As(err, &unseen) {
			return v.review(unseen)
		}
		if errors.Is(err, library.ErrCancelled) {
			return "", nil, err
		}
		msg, err := skillOperationResult(skillAddNew, nil, result, err)
		return msg, nil, err
	case v.dir != "":
		// ProjectSkill replaces the project's list, unlike SomeSkillsAgents.
		result, err = library.ProjectSkill(v.dir, change.give, slices.Concat(change.keep, change.agents))
	default:
		result, err = library.SomeSkillsAgents([]string{change.give}, change.agents, true)
	}
	msg, err := skillOperationResult(change.verb(), nil, result, err)
	return msg, nil, err
}

func (v dependencyPreview) review(unseen *library.UnseenError) (string, []library.HeldUpdate, error) {
	incomplete := errors.New("依赖扫描警告不完整或已变更，请重新检查技能来源")
	if len(unseen.Held) == 0 {
		return "", nil, incomplete
	}
	for _, h := range unseen.Held {
		if !slices.ContainsFunc(v.change.add, func(c library.SkillCall) bool { return c.Name == h.Name }) ||
			strings.TrimSpace(h.Seen) == "" || strings.Contains(h.Seen, ",") ||
			h.Report.Warns() == 0 || h.Report.Off || h.Report.More != 0 {
			return "", nil, incomplete
		}
	}
	return "", slices.Concat(v.held, unseen.Held), nil
}
