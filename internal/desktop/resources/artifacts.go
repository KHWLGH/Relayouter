package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type ArtCollection struct {
	Items, archived []widgets.Item
	ByID            map[string]*artifact.Artifact
	shared          map[string]bool
	folders         []string
	issue           string
}

func ReadWorks(ctx context.Context) (*ArtCollection, error) {
	list, err := artifact.List()
	if err != nil && len(list) == 0 {
		return nil, err
	}
	out := &ArtCollection{ByID: map[string]*artifact.Artifact{}, shared: map[string]bool{}, issue: core.ErrorText(err)}
	for _, a := range list {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		note := widgets.Fallback(a.Folder, "本机") + "   /   " + a.Updated.Local().Format("01-02 15:04")
		if a.Pinned {
			note = "已置顶   /   " + note
		}
		if a.Folder != "" {
			out.folders = append(out.folders, a.Folder)
		}
		// Never keep owner or LAN tokens in the catalog.
		shared, shareErr := artifact.Shared(a.ID)
		lan, lanErr := artifact.LANShared(a.ID)
		if shared != nil || lan != nil {
			out.shared[a.ID] = true
		}
		if out.issue == "" {
			out.issue = widgets.Fallback(core.ErrorText(shareErr), core.ErrorText(lanErr))
		}
		e := widgets.Item{ID: a.ID, Name: a.Title, Note: note}
		out.ByID[a.ID] = a
		if a.Archived {
			out.archived = append(out.archived, e)
		} else {
			out.Items = append(out.Items, e)
		}
	}
	slices.Sort(out.folders)
	out.folders = slices.Compact(out.folders)
	slices.SortStableFunc(out.Items, func(a, b widgets.Item) int {
		return pinOrder(out.ByID[a.ID]) - pinOrder(out.ByID[b.ID])
	})
	return out, nil
}

func pinOrder(a *artifact.Artifact) int {
	if a.Pinned {
		return 0
	}
	return 1
}

func (d *Library) artifactItems(art *ArtCollection) []widgets.Item {
	source := art.Items
	if d.ArtifactTab == "已归档" {
		source = art.archived
	}
	var items []widgets.Item
	for _, item := range source {
		a := art.ByID[item.ID]
		if a == nil || d.artFolder != "" && a.Folder != d.artFolder {
			continue
		}
		if d.ArtifactTab == "已置顶" && !a.Pinned || d.ArtifactTab == "已分享" && !art.shared[item.ID] {
			continue
		}
		items = append(items, item)
	}
	return items
}

func (d *Library) ArtifactActions(c *ui.Context) {
	current := widgets.Fallback(d.ArtifactTab, "当前作品")
	tabs := widgets.Values([]string{"当前作品", "已置顶", "已分享", "已归档"})
	choose := func(tab string) {
		d.ArtifactTab = tab
		d.artMenu = core.Collection{}
	}
	// Reserve the page title and action buttons before laying out the tabs.
	available := d.ContentWidth - 168
	for _, key := range []string{"新建作品", "导入"} {
		if key == "导入" && d.ContentWidth < 690 {
			continue
		}
		width, _ := c.MeasureText(0, ui.Span{Text: i18n.T(key), Size: 13, Font: c.Theme().Font})
		available -= width + 37
	}
	if widgets.FitsChoices(c, tabs, available) {
		for _, tab := range tabs {
			widgets.TabButton(c, tab.Name, current == tab.Value, func() { choose(tab.Value) })
		}
	} else {
		widgets.SelectValue(c, "作品筛选", current, tabs, choose).Width(min(175, max(120, available)))
	}
	if d.ContentWidth >= 690 {
		widgets.Button(c, "导入", false, d.importArtifact)
	}
	widgets.IconButton(c, "plus", "新建作品", true, d.newArtifact)
	widgets.MoreMenu(c, "作品选项", func(m *ui.Menu) {
		if m.Item(i18n.T("导入分享链接")).Chosen() {
			d.importArtifact()
		}
		if m.Item(i18n.T("分享服务器")).Chosen() {
			d.editShareSite(nil)
		}
	})
}

func (d *Library) ArtifactShortcuts(c *ui.Context) {
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyN) && !d.Saving:
		d.newArtifact()
	case c.Shortcut(ui.Cmd, ui.KeyF):
		d.artMenu.FocusSearch = true
	case c.Shortcut(0, ui.KeyEscape):
		d.artMenu.Search = ""
	}
}

func (d *Library) Artifacts(c *ui.Context, art *ArtCollection) {
	if art.issue != "" {
		widgets.Tip(c, widgets.Label(c, "部分作品或分享状态读取失败　"+art.issue, 13, widgets.Body).MarginY(8), art.issue)
	}
	if len(art.folders) > 0 || d.artFolder != "" {
		widgets.Row(c, 42).Gap(8).Children(func() {
			folders := append([]widgets.NamedValue{{Name: "全部文件夹"}}, widgets.Values(art.folders)...)
			widgets.PickValue(c, "作品文件夹", "folder", widgets.NameOf(folders, d.artFolder), d.artFolder, folders, func(value string) {
				d.artFolder, d.artMenu = value, core.Collection{}
			}).Width(min(260, d.ContentWidth*.4))
			if d.artFolder != "" {
				widgets.Quick(c, "close", "清除文件夹筛选", func() { d.artFolder = "" })
			}
		})
		widgets.Rule(c)
	}
	items := d.artifactItems(art)
	if len(items) == 0 {
		widgets.EmptyPage(c).Children(func() {
			widgets.EmptyScene(c, widgets.WindblownPages, "这里还没有作品")
			if len(art.Items)+len(art.archived) == 0 {
				widgets.Button(c, "导入分享链接", false, d.importArtifact)
			}
		})
		return
	}
	d.Split(c, &d.artMenu, "作品或文件夹", items, nil, func(id string) {
		a := art.ByID[id]
		open := func(version int) {
			if datadir.Independent() && d.Running == nil {
				d.Tell("请先启动当前目录的网关")
				return
			}
			go func() {
				if !gateway.Running() {
					d.Win.Update(func() { d.Tell("请先启动本机网关") })
					return
				}
				address := gateway.ArtifactLocalURL(id, version)
				d.Win.Update(func() {
					if err := mygo.Shell.OpenExternal(address); err != nil {
						d.ReportError(err)
					}
				})
			}()
		}
		meta := widgets.Fallback(a.Folder, i18n.T("本机作品"))
		if art.shared[id] {
			meta += "  " + i18n.T("已分享")
		}
		widgets.RawTitleRow(c, a.Title, meta, func() {
			widgets.Button(c, "编辑", false, func() { d.editArtifact(a) })
			widgets.IconButton(c, "up", "打开", true, func() { open(0) }).Disabled(len(a.Versions) == 0)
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
			widgets.Quick(c, "details", "存储用量", func() { d.artifactStorage(a) })
			widgets.Quick(c, "copy", "创建副本", func() {
				var duplicateID string
				d.Host.ChangeAfter("已创建副本", func() error {
					if err := checkArtifact(a); err != nil {
						return err
					}
					duplicate, err := artifact.Duplicate(a.ID)
					if err == nil {
						duplicateID = duplicate.ID
					}
					return err
				}, func() { d.selectArtifact(duplicateID) })
			}).Disabled(d.Saving || d.Works.Busy || a.Latest() == nil)
			widgets.Quick(c, "trash", "删除作品", func() {
				d.Host.Confirm("删除作品", "删除「"+a.Title+"」的全部版本并撤下分享链接。", "删除", func() error {
					if err := checkArtifact(a); err != nil {
						return err
					}
					return artifact.Delete(a.ID)
				})
			}).Disabled(d.Saving || d.Works.Busy)
			widgets.Button(c, "分享", false, func() { d.shareArtifact(a) }).Disabled(a.Latest() == nil || d.Saving)
		})
		widgets.ScrollPage(c, "versions", func() {
			if strings.TrimSpace(a.Description) != "" {
				widgets.RawParagraph(c, a.Description)
			}
			widgets.Row(c, 38).Gap(8).Children(func() {
				widgets.Heading(c, "版本历史")
				widgets.Label(c, widgets.Number(len(a.Versions)), 13, widgets.Body)
				ui.Spacer(c)
				widgets.Label(c, i18n.F("更新于 %s", a.Updated.Local().Format("01-02 15:04")), 13, widgets.Body)
			})
			widgets.Rule(c)
			versions := slices.Clone(a.Versions)
			slices.Reverse(versions)
			for _, v := range versions {
				widgets.Action(c, fmt.Sprintf("打开版本 %d", v.N), func() { open(v.N) }).FillWidth().Height(57).Gap(12).PaddingX(6).Children(func() {
					widgets.Label(c, fmt.Sprintf("v%d", v.N), 14, widgets.Body).Font(widgets.Tokens.Font.Mo)
					if v.Agent != "" && v.Agent != artifact.PageAgent {
						widgets.Brand(c, v.Agent, d.Clients.Icons[v.Agent], 18)
					}
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						title := widgets.Fallback(v.Label, widgets.Fallback(v.Title, a.Title))
						widgets.RawTip(c, widgets.RawLabel(c, title, 14, widgets.Ink).FontWeight(620), title)
						size := widgets.ByteLabel(v.Size)
						files := i18n.F("%d 个文件  %s", len(v.Files)+1, size)
						if len(v.Files) == 0 {
							files = i18n.F("1 个文件  %s", size)
						}
						widgets.Label(c, files, 12, widgets.Body)
					})
					widgets.Label(c, v.At.Local().Format("01-02 15:04"), 13, widgets.Body)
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
	if !live.Updated.Equal(a.Updated) || live.Title != a.Title || live.Folder != a.Folder || live.Description != a.Description || live.Archived != a.Archived || live.Pinned != a.Pinned || len(live.Versions) != len(a.Versions) {
		return core.ErrChanged
	}
	if latest := live.Latest(); latest != nil && latest.N != a.Latest().N {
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
