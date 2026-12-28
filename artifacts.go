package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
)

type artCollection struct {
	items, archived []item
	byID            map[string]*artifact.Artifact
}

func readWorks(ctx context.Context) (*artCollection, error) {
	list, err := artifact.List()
	if err != nil {
		return nil, err
	}
	out := &artCollection{byID: map[string]*artifact.Artifact{}}
	for _, a := range list {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		note := fallback(a.Folder, "本机") + "   /   " + a.Updated.Local().Format("01-02 15:04")
		if a.Pinned {
			note = "已置顶   /   " + note
		}
		e := item{a.ID, a.Title, note}
		out.byID[a.ID] = a
		if a.Archived {
			out.archived = append(out.archived, e)
		} else {
			out.items = append(out.items, e)
		}
	}
	return out, nil
}
func (d *desktop) artifacts(c *ui.Context, art *artCollection) {
	items := art.items
	if d.artifactTab == "已归档" {
		items = art.archived
	}
	if len(items) == 0 {
		if d.artifactTab == "已归档" {
			empty(c, "没有已归档的作品")
			return
		}
		empty(c, "Agent 通过 Magpie Artifacts 创建的作品会出现在这里。")
		button(c, "查看网关", false, func() { d.visit("Gateway", "") })
		return
	}
	d.split(c, &d.artMenu, "作品或文件夹", items, nil, func(id string) {
		a := art.byID[id]
		open := func(version int) {
			go func() {
				if !gateway.Running() {
					d.win.Update(func() { d.tell("请先启动本机网关") })
					return
				}
				address := gateway.ArtifactLocalURL(id, version)
				d.win.Update(func() {
					if err := mygo.Shell.OpenExternal(address); err != nil {
						d.tell(errorText(err))
					}
				})
			}()
		}
		titleRow(c, a.Title, fallback(a.Folder, "本机作品"), func() {
			button(c, "编辑", false, func() { d.editArtifact(a) })
			button(c, "浏览器打开", true, func() { open(0) }).Disabled(len(a.Versions) == 0)
		})
		rule(c)
		row(c, 49).Gap(8).Children(func() {
			pin, archive := "置顶", "归档"
			if a.Pinned {
				pin = "取消置顶"
			}
			if a.Archived {
				archive = "取消归档"
			}
			button(c, pin, false, func() {
				next := !a.Pinned
				d.change("已"+pin, func() error { return updateArtifact(a, artifact.MetaPatch{Pinned: &next}) })
			}).Disabled(d.saving || d.works.busy)
			button(c, archive, false, func() {
				next := !a.Archived
				d.change("已"+archive, func() error { return updateArtifact(a, artifact.MetaPatch{Archived: &next}) })
			}).Disabled(d.saving || d.works.busy)
			ui.Spacer(c)
			button(c, "创建副本", false, func() {
				var duplicateID string
				d.changeAfter("已创建副本", func() error {
					duplicate, err := artifact.Duplicate(a.ID)
					if err == nil {
						duplicateID = duplicate.ID
					}
					return err
				}, func() {
					d.artifactTab = "当前作品"
					d.artMenu = collection{selected: duplicateID}
				})
			}).Disabled(d.saving || d.works.busy)
		})
		scrollPage(c, "versions", func() {
			ui.Box(c).FillWidth().Height(146).MarginY(9).Background(sky).Clip().Children(func() {
				echo(c, fmt.Sprintf("%02d", len(a.Versions)), "", 24, 0, 88)
				label(c, "/   VERSIONS", 13, skyInk).Font(tokens.Font.Mo).Absolute().Left(29).Bottom(16)
				ui.Column(c).Absolute().Right(24).Top(35).Gap(10).AlignItems(ui.End).Children(func() {
					label(c, "最新版本", 14, skyInk)
					label(c, a.Updated.Local().Format("2006.01.02  15:04"), 18, skyInk)
					label(c, "本机网关", 13, skyInk)
				})
			})
			if a.Description != "" {
				paragraph(c, a.Description)
			}
			sectionLabel(c, "版本历史")
			versions := slices.Clone(a.Versions)
			slices.SortFunc(versions, func(a, b artifact.Version) int { return b.At.Compare(a.At) })
			for _, v := range versions {
				action(c, fmt.Sprintf("打开版本 %d", v.N), func() { open(v.N) }).FillWidth().Height(65).Gap(18).PaddingX(8).Children(func() {
					label(c, fmt.Sprintf("%02d", v.N), 14, body).Font(tokens.Font.Mo)
					flex(label(c, fallback(v.Label, fallback(v.Title, v.Agent)), 15, ink))
					label(c, v.At.Local().Format("01-02 15:04"), 14, body)
					label(c, "打开", 14, ink)
					icon(c, "up", 16, ink)
				})
				rule(c)
			}
		})
	})
}
func (d *desktop) editArtifact(a *artifact.Artifact) {
	title, folder, description := a.Title, a.Folder, a.Description
	d.promptSheet(&sheet{title: "编辑作品", body: func(c *ui.Context) {
		input(c, "标题", "作品名称", &title)
		input(c, "文件夹", "文件夹名称", &folder)
		area(c, "简介", &description, 108)
	}, apply: func(context.Context) (string, error) {
		return "", updateArtifact(a, artifact.MetaPatch{Title: &title, Description: &description, Folder: &folder})
	}})
}

func updateArtifact(a *artifact.Artifact, patch artifact.MetaPatch) error {
	live, err := artifact.Get(a.ID)
	if err != nil {
		return err
	}
	if !live.Updated.Equal(a.Updated) || live.Title != a.Title || live.Folder != a.Folder || live.Description != a.Description || live.Archived != a.Archived || live.Pinned != a.Pinned {
		return errChanged
	}
	_, err = artifact.SetMeta(a.ID, patch)
	return err
}
