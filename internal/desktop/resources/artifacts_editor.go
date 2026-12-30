package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) OpenWork(id string) {
	d.selectArtifact(id)
	d.Host.Visit("Artifacts", "")
}

func (d *Library) selectArtifact(id string) {
	d.ArtifactTab = "当前作品"
	d.artFolder = ""
	d.artMenu = core.Collection{Selected: id}
}

func artifactTemplates() []widgets.NamedValue {
	names := map[string]string{
		"docs": "文档", "slides": "演示文稿", "motion": "动效", "design": "设计画布",
		"sheets": "电子表格", "data": "数据看板", "whiteboard": "白板", "3d": "3D 场景",
	}
	var values []widgets.NamedValue
	for _, t := range artifact.ArtifactTypes() {
		values = append(values, widgets.NamedValue{Value: t.ID, Name: widgets.Fallback(names[t.ID], t.Name)})
	}
	return values
}

func (d *Library) newArtifact() {
	templates := artifactTemplates()
	kind := "docs"
	var title, description string
	d.Host.PromptSheet(&core.Sheet{Title: "新建作品", Submit: "创建", Body: func(c *ui.Context) {
		widgets.NamedChoice(c, "模板", &kind, templates)
		widgets.Input(c, "标题", "新建"+widgets.NameOf(templates, kind), &title)
		widgets.Area(c, "简介（可选）", &description, 108)
	}, Apply: func(ctx context.Context) (string, error) {
		name := widgets.Fallback(strings.TrimSpace(title), "新建"+widgets.NameOf(templates, kind))
		a, err := artifact.CreateFromType(kind, name, strings.TrimSpace(description), "")
		if err != nil {
			return "", err
		}
		return a.ID, nil
	}, Success: d.selectArtifact})
}

func (d *Library) importArtifact() {
	var address, invite string
	var codeStayed bool
	d.Host.PromptSheet(&core.Sheet{Title: "导入作品", Submit: "导入", Body: func(c *ui.Context) {
		widgets.Input(c, "分享链接", "https://…/a/…", &address)
		widgets.Input(c, "邀请码（可选）", "链接已含邀请信息时可留空", &invite).Password()
	}, Apply: func(ctx context.Context) (string, error) {
		if strings.TrimSpace(address) == "" {
			return "", errors.New("请输入作品分享链接")
		}
		a, err := artifact.ImportShared(ctx, strings.TrimSpace(address), strings.TrimSpace(invite), "")
		if err != nil {
			return "", err
		}
		codeStayed = artifact.CodeStayed(a.Latest())
		return a.ID, nil
	}, Dismiss: func() { address, invite = "", "" }, Success: func(id string) {
		d.selectArtifact(id)
		if codeStayed {
			d.Tell("已导入本机副本，服务端代码留在原作品中")
		}
	}})
}

func (d *Library) editShareSite() {
	d.Host.Prepare("分享服务器", func(context.Context) (*core.Sheet, error) {
		before, active := artifact.ConfiguredShareSite(), artifact.ShareSite()
		value := before
		return &core.Sheet{Title: "分享服务器", Body: func(c *ui.Context) {
			widgets.KeyValue(c, "当前服务器", active)
			widgets.Input(c, "自托管地址", "留空使用默认服务器", &value)
			widgets.Paragraph(c, "新分享会使用此地址。已发布的链接仍由原服务器管理。")
		}, Apply: func(context.Context) (string, error) {
			if artifact.ConfiguredShareSite() != before {
				return "", core.ErrChanged
			}
			return artifact.SetShareSite(strings.TrimSpace(value))
		}}, nil
	})
}

func (d *Library) artifactStorage(a *artifact.Artifact) {
	d.Host.Prepare("存储用量", func(context.Context) (*core.Sheet, error) {
		stats, err := artifact.StorageStats(a.ID)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: "存储用量", Body: func(c *ui.Context) {
			widgets.Heading(c, a.Title)
			widgets.KeyValue(c, "全部版本", widgets.ByteLabel(stats.VersionsBytes))
			widgets.KeyValue(c, fmt.Sprintf("本机数据 · %d 条", stats.DBDocs), widgets.ByteLabel(stats.DBBytes))
			widgets.KeyValue(c, fmt.Sprintf("上传附件 · %d 个", stats.AssetFiles), widgets.ByteLabel(stats.AssetBytes))
			widgets.Rule(c)
			widgets.KeyValue(c, "合计", widgets.ByteLabel(stats.TotalBytes))
			if stats.DBDocs > 0 {
				widgets.LinkRow(c, "清空本机数据", widgets.ByteLabel(stats.DBBytes), func() {
					d.clearArtifactStorage(a, stats, true)
				})
			}
			if stats.AssetFiles > 0 {
				widgets.LinkRow(c, "删除全部附件", widgets.ByteLabel(stats.AssetBytes), func() {
					d.clearArtifactStorage(a, stats, false)
				})
			}
		}}, nil
	})
}

func (d *Library) clearArtifactStorage(a *artifact.Artifact, before artifact.ArtifactStats, data bool) {
	title, what, clear := "删除全部附件", "所有已上传附件", artifact.ClearAssets
	if data {
		title, what, clear = "清空本机数据", "本机保存的全部数据", artifact.ClearData
	}
	s := core.Confirmation(title, "将永久删除「"+a.Title+"」的"+what+"。", "确认删除", func() error {
		if err := checkArtifact(a); err != nil {
			return err
		}
		stats, err := artifact.StorageStats(a.ID)
		if err != nil {
			return err
		}
		if stats != before {
			return core.ErrChanged
		}
		return clear(a.ID)
	})
	s.Success = func(string) { d.artifactStorage(a) }
	d.Host.PromptSheet(s)
}
