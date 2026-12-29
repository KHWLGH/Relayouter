package resources

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type ArtCollection struct {
	Items, archived []widgets.Item
	ByID            map[string]*artifact.Artifact
}

func ReadWorks(ctx context.Context) (*ArtCollection, error) {
	list, err := artifact.List()
	if err != nil {
		return nil, err
	}
	out := &ArtCollection{ByID: map[string]*artifact.Artifact{}}
	for _, a := range list {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		note := widgets.Fallback(a.Folder, "本机") + "   /   " + a.Updated.Local().Format("01-02 15:04")
		if a.Pinned {
			note = "已置顶   /   " + note
		}
		e := widgets.Item{ID: a.ID, Name: a.Title, Note: note}
		out.ByID[a.ID] = a
		if a.Archived {
			out.archived = append(out.archived, e)
		} else {
			out.Items = append(out.Items, e)
		}
	}
	return out, nil
}

func (d *Library) Artifacts(c *ui.Context, art *ArtCollection) {
	items := art.Items
	if d.ArtifactTab == "已归档" {
		items = art.archived
	}
	if len(items) == 0 {
		if d.ArtifactTab == "已归档" {
			widgets.Empty(c, "没有已归档的作品")
			return
		}
		widgets.Empty(c, "Agent 通过 Magpie Artifacts 创建的作品会出现在这里。")
		widgets.Button(c, "查看网关", false, func() { d.Host.Visit("Gateway", "") })
		return
	}
	d.Split(c, &d.artMenu, "作品或文件夹", items, nil, func(id string) {
		a := art.ByID[id]
		open := func(version int) {
			go func() {
				if !gateway.Running() {
					d.Win.Update(func() { d.Tell("请先启动本机网关") })
					return
				}
				address := gateway.ArtifactLocalURL(id, version)
				d.Win.Update(func() {
					if err := mygo.Shell.OpenExternal(address); err != nil {
						d.Tell(core.ErrorText(err))
					}
				})
			}()
		}
		widgets.TitleRow(c, a.Title, widgets.Fallback(a.Folder, "本机作品"), func() {
			widgets.Button(c, "编辑", false, func() { d.editArtifact(a) })
			widgets.Button(c, "浏览器打开", true, func() { open(0) }).Disabled(len(a.Versions) == 0)
		})
		widgets.Rule(c)
		widgets.Row(c, 49).Gap(8).Children(func() {
			pin, archive := "置顶", "归档"
			if a.Pinned {
				pin = "取消置顶"
			}
			if a.Archived {
				archive = "取消归档"
			}
			widgets.Button(c, pin, false, func() {
				next := !a.Pinned
				d.Host.Change("已"+pin, func() error { return updateArtifact(a, artifact.MetaPatch{Pinned: &next}) })
			}).Disabled(d.Saving || d.Works.Busy)
			widgets.Button(c, archive, false, func() {
				next := !a.Archived
				d.Host.Change("已"+archive, func() error { return updateArtifact(a, artifact.MetaPatch{Archived: &next}) })
			}).Disabled(d.Saving || d.Works.Busy)
			ui.Spacer(c)
			widgets.Quick(c, "trash", "删除作品", func() {
				d.Host.Confirm("删除作品", "删除「"+a.Title+"」的全部版本并撤下分享链接。", "删除", func() error {
					if err := checkArtifact(a); err != nil {
						return err
					}
					return artifact.Delete(a.ID)
				})
			}).Disabled(d.Saving || d.Works.Busy)
			widgets.Button(c, "创建副本", false, func() {
				var duplicateID string
				d.Host.ChangeAfter("已创建副本", func() error {
					duplicate, err := artifact.Duplicate(a.ID)
					if err == nil {
						duplicateID = duplicate.ID
					}
					return err
				}, func() {
					d.ArtifactTab = "当前作品"
					d.artMenu = core.Collection{Selected: duplicateID}
				})
			}).Disabled(d.Saving || d.Works.Busy)
		})
		widgets.ScrollPage(c, "versions", func() {
			ui.Box(c).FillWidth().Height(146).MarginY(9).Background(widgets.Sky).Clip().Children(func() {
				widgets.Echo(c, fmt.Sprintf("%02d", len(a.Versions)), "", 24, 0, 88)
				widgets.Label(c, "/   VERSIONS", 13, widgets.SkyInk).Font(widgets.Tokens.Font.Mo).Absolute().Left(29).Bottom(16)
				ui.Column(c).Absolute().Right(24).Top(35).Gap(10).AlignItems(ui.End).Children(func() {
					widgets.Label(c, "最新版本", 14, widgets.SkyInk)
					widgets.Label(c, a.Updated.Local().Format("2006.01.02  15:04"), 18, widgets.SkyInk)
					widgets.Label(c, "本机网关", 13, widgets.SkyInk)
				})
			})
			if a.Description != "" {
				widgets.Paragraph(c, a.Description)
			}
			widgets.SectionLabel(c, "版本历史")
			versions := slices.Clone(a.Versions)
			slices.SortFunc(versions, func(a, b artifact.Version) int { return b.At.Compare(a.At) })
			for _, v := range versions {
				widgets.Action(c, fmt.Sprintf("打开版本 %d", v.N), func() { open(v.N) }).FillWidth().Height(65).Gap(18).PaddingX(8).Children(func() {
					widgets.Label(c, fmt.Sprintf("%02d", v.N), 14, widgets.Body).Font(widgets.Tokens.Font.Mo)
					widgets.Flex(widgets.Label(c, widgets.Fallback(v.Label, widgets.Fallback(v.Title, v.Agent)), 15, widgets.Ink))
					widgets.Label(c, v.At.Local().Format("01-02 15:04"), 14, widgets.Body)
					widgets.Label(c, "打开", 14, widgets.Ink)
					widgets.Icon(c, "up", 16, widgets.Ink)
				})
				widgets.Rule(c)
			}
		})
	})
}

func (d *Library) editArtifact(a *artifact.Artifact) {
	title, folder, description := a.Title, a.Folder, a.Description
	d.Host.PromptSheet(&core.Sheet{Title: "编辑作品", Body: func(c *ui.Context) {
		widgets.Input(c, "标题", "作品名称", &title)
		widgets.Input(c, "文件夹", "文件夹名称", &folder)
		widgets.Area(c, "简介", &description, 108)
	}, Apply: func(context.Context) (string, error) {
		return "", updateArtifact(a, artifact.MetaPatch{Title: &title, Description: &description, Folder: &folder})
	}})
}

func checkArtifact(a *artifact.Artifact) error {
	live, err := artifact.Get(a.ID)
	if err != nil {
		return err
	}
	if !live.Updated.Equal(a.Updated) || live.Title != a.Title || live.Folder != a.Folder || live.Description != a.Description || live.Archived != a.Archived || live.Pinned != a.Pinned {
		return core.ErrChanged
	}
	return nil
}

func updateArtifact(a *artifact.Artifact, patch artifact.MetaPatch) error {
	if err := checkArtifact(a); err != nil {
		return err
	}
	_, err := artifact.SetMeta(a.ID, patch)
	return err
}
