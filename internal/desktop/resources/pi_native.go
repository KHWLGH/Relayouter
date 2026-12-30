package resources

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep discovery, CLI invocations and cross-machine copies replaceable in offline tests.
var (
	piRead         = library.ReadPiExtensions
	piInstall      = library.InstallPiPackage
	piRemove       = library.RemovePiPackage
	piCopy         = library.CopyPi
	piSetExtension = library.SetPiExtension
	piSetPackage   = library.SetPiPackage
)

func visiblePis() []library.PiHere {
	hidden := settings.Ref().AgentsHidden
	var out []library.PiHere
	for _, pi := range piRead().Pis {
		if pi.ID != "" && !slices.Contains(hidden, pi.ID) {
			out = append(out, pi)
		}
	}
	return out
}

func piUnavailable(pi library.PiHere) string {
	switch {
	case pi.Asleep:
		return "WSL 实例未运行"
	case pi.ID == "" || pi.Err != "":
		return "无法读取实例设置"
	}
	return ""
}

func piLabel(pi library.PiHere) string {
	if pi.Name != "" && strings.EqualFold(pi.Name, pi.ID) {
		return redact.Scrub(pi.Name)
	}
	if pi.Name != "" && pi.Name != pi.ID {
		return redact.Scrub(pi.Name + " · " + pi.ID)
	}
	return redact.Scrub(pi.ID)
}

func piSafeName(name, fallback string) string {
	if nativeBase.MatchString(name) && redact.Scrub(name) == name {
		return name
	}
	return fallback
}

func piPackageLabel(pkg library.PiPackage) string {
	if nativeNPM.MatchString(pkg.Source) {
		return redact.Scrub(strings.TrimPrefix(pkg.Source, "npm:"))
	}
	if pkg.Kind == "git" || pkg.Kind == "local" {
		return piSafeName(pkg.Name, "来源隐藏")
	}
	return "来源隐藏"
}

// Pi removes every pin of the same package, and rejects a copy of another pin.
func piPackageID(pkg library.PiPackage) string {
	if pkg.ID != "" {
		return pkg.ID
	}
	return piSourceID(pkg.Source)
}

func piLink(c *ui.Context, title, note string, open func()) {
	nativeActionRow(c, "", title, note, open)
}

func (d *Library) piExtension(lib *ResourceLibrary, pi library.PiHere, x library.PiExt, name, note string) {
	matches := 0
	for _, ext := range pi.Extensions {
		if ext.ID == x.ID {
			matches++
		}
	}
	d.Host.PromptSheet(&core.Sheet{Title: "Pi 独立扩展", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "实例", piLabel(pi))
		widgets.Paragraph(c, name+" · "+note)
		if matches > 1 {
			widgets.Paragraph(c, "扩展路径重复，请先在 Pi 设置中核对。")
			return
		}
		if x.ID == "" || matches == 0 {
			widgets.Paragraph(c, core.ErrChanged.Error())
			return
		}
		verb := widgets.SwitchText(x.On) + "扩展"
		piLink(c, verb, "修改此实例的加载设置", func() {
			d.confirmPi(lib, verb, name, "影响此实例的所有项目。下次启动 Pi 或执行 /reload 时生效。", []library.PiHere{pi}, func() (string, error) {
				_, err := piSetExtension(pi.ID, x.ID, !x.On)
				return "已更新扩展，重启 Pi 或执行 /reload 后生效", err
			})
		})
		if x.ID == "extensions" && !x.Listed {
			widgets.Paragraph(c, "整个 extensions 目录是一个扩展，请手动复制。")
			return
		}
		piLink(c, "复制到其他实例", "复制文件或目录，跳过 node_modules", func() {
			d.copyPi(lib, pi, piTransfer{name: name, ext: x.ID})
		})
	}})
}

func (d *Library) piPackage(lib *ResourceLibrary, pi library.PiHere, pkg library.PiPackage, row nativePackage) {
	d.Host.PromptSheet(&core.Sheet{Title: "Pi 原生包", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "实例", piLabel(pi))
		widgets.Paragraph(c, row.name+" · "+row.status(lib.projects))
		if n := pkg.Scan.Warns(); n > 0 {
			widgets.Paragraph(c, fmt.Sprintf("包检查发现 %d 条警告，请核对来源。", n))
		}
		if row.duplicate || row.source == "" {
			return
		}
		if !row.filtered {
			verb := widgets.SwitchText(row.on) + "整个包"
			piLink(c, verb, "修改此实例的加载设置", func() {
				text := "影响此实例的所有项目。下次启动 Pi 或执行 /reload 时生效。"
				if row.missing {
					text += "Pi 下次启动时可能安装此包。"
				}
				d.confirmPi(lib, verb, row.name, text, []library.PiHere{pi}, func() (string, error) {
					_, err := piSetPackage(pi.ID, row.source, !row.on)
					return "已更新包，重启 Pi 或执行 /reload 后生效", err
				})
			})
		}
		portable := pkg.Kind != "local" && piPortable(row.source)
		if portable {
			piLink(c, "复制到其他实例", "复制来源、版本和筛选设置", func() {
				d.copyPi(lib, pi, piTransfer{name: row.name, source: row.source, id: piPackageID(pkg)})
			})
		}
		piLink(c, "卸载原生包", "从此实例移除", func() {
			text := "从实例的 settings.json 移除包。可运行 Pi 命令时还会执行 pi remove 卸载包。项目单独声明的来源仍可加载。"
			d.confirmPi(lib, "卸载", row.name, text, []library.PiHere{pi}, func() (string, error) {
				res, err := piRemove(pi.ID, row.source)
				if res != nil && res.Pending {
					return "已从设置移除，Pi 下次启动时停止加载", err
				}
				return "已卸载 Pi 包", err
			})
		})
		if !portable || row.filtered {
			return
		}
		widgets.SectionLabel(c, "项目分配")
		if len(lib.projects) == 0 {
			widgets.Empty(c, "请先在资源库添加项目")
		}
		for i, project := range lib.projects {
			label := "在项目中启用"
			switch row.assigned(project) {
			case "on":
				label = "管理分配 · 已启用"
			case "off":
				label = "管理分配 · 已暂停"
			}
			piLink(c.Key(i), label, project.Dir, func() {
				d.openPiProject(lib, project, row.source, []library.PiHere{pi})
			})
		}
	}})
}

type piTransfer struct {
	name, ext, source, id string
}

func (item piTransfer) conflict(pi library.PiHere) string {
	if reason := piUnavailable(pi); reason != "" {
		return reason
	}
	if item.ext != "" {
		for _, x := range pi.Extensions {
			if !x.Listed && x.Name == item.name {
				return "已存在同名扩展"
			}
		}
	} else if slices.ContainsFunc(pi.Packages, func(pkg library.PiPackage) bool { return piPackageID(pkg) == item.id }) {
		return "已配置此包"
	}
	return ""
}

func (d *Library) copyPi(lib *ResourceLibrary, from library.PiHere, item piTransfer) {
	d.pickPi(lib, item, from.ID, func(to library.PiHere) {
		note := "把来源及其筛选配置写入目标实例的 settings.json。目标 Pi 下次启动时安装此包。"
		if item.ext != "" {
			note = "将扩展复制到目标实例的 extensions 目录，跳过 node_modules。目标实例可能自动加载该扩展。"
		}
		d.confirmPi(lib, "复制", item.name, note, []library.PiHere{from, to}, func() (string, error) {
			res, err := piCopy(from.ID, to.ID, item.ext, item.source)
			if item.source != "" {
				return "已复制配置，目标 Pi 下次启动时安装", err
			}
			if res != nil && res.Install != "" {
				return "扩展已复制，请在目标扩展目录运行 npm install", err
			}
			return "扩展已复制，重启目标 Pi 或执行 /reload 后生效", err
		})
	})
}

func (d *Library) pickPi(lib *ResourceLibrary, item piTransfer, from string, choose func(library.PiHere)) {
	const title = "选择目标实例"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if _, err := lib.current(); err != nil {
			return nil, core.ErrChanged
		}
		pis := visiblePis()
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.Paragraph(c, item.name)
			available := false
			for _, pi := range pis {
				if pi.ID == from {
					continue
				}
				if reason := item.conflict(pi); reason != "" {
					widgets.Paragraph(c, piLabel(pi)+" · "+reason)
					continue
				}
				available = true
				piLink(c, piLabel(pi), "选择此实例并查看影响", func() { choose(pi) })
			}
			if !available {
				widgets.Empty(c, "暂无可用的目标实例")
			}
		}}, ctx.Err()
	})
}

func (d *Library) confirmPi(lib *ResourceLibrary, verb, name, note string, instances []library.PiHere, run func() (string, error)) {
	for i := range instances {
		instances[i].Extensions = slices.Clone(instances[i].Extensions)
		instances[i].Packages = slices.Clone(instances[i].Packages)
	}
	d.Host.PromptSheet(&core.Sheet{Title: "确认" + verb, Submit: verb, Body: func(c *ui.Context) {
		widgets.Paragraph(c, name)
		if len(instances) == 2 {
			widgets.KeyValue(c, "来源实例", piLabel(instances[0]))
		}
		widgets.KeyValue(c, "目标实例", piLabel(instances[len(instances)-1]))
		widgets.Paragraph(c, note)
	}, Apply: func(ctx context.Context) (string, error) {
		return applyPi(ctx, lib, instances, func() (string, error) {
			msg, err := run()
			if err != nil {
				// pi remove may already have removed the entry even on CLI failure.
				return "", errors.New("Pi 操作未完成，请刷新后核对实例设置和安装状态")
			}
			return msg, nil
		})
	}, Success: d.Tell})
}

func applyPi(ctx context.Context, lib *ResourceLibrary, instances []library.PiHere, run func() (string, error)) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(instances) != 0 {
		current := visiblePis()
		for _, want := range instances {
			// Compare the raw filters and resolved extension entries too. A copy
			// depends on both snapshots, even if the visible labels still match.
			i := slices.IndexFunc(current, func(p library.PiHere) bool { return p.ID == want.ID })
			if i < 0 || piUnavailable(want) != "" || !reflect.DeepEqual(current[i], want) {
				return "", core.ErrChanged
			}
		}
	}
	if _, err := lib.current(); err != nil {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return run()
}
