package resources

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Arguments have an order and may contain whitespace, newlines or even
// be empty. Never round-trip existing arguments through a line editor.
type serverArgument struct {
	id      int
	value   string
	removed bool
}

func (e *serverEditor) addArguments(values ...string) {
	for _, v := range values {
		e.arguments = append(e.arguments, serverArgument{id: len(e.arguments), value: v})
	}
}

func (e *serverEditor) pendingArgs() []string {
	if e.lines == "" {
		return nil
	}
	return strings.Split(strings.ReplaceAll(e.lines, "\r\n", "\n"), "\n")
}

func (e *serverEditor) args() []string {
	var values []string
	for _, a := range e.arguments {
		if !a.removed {
			values = append(values, a.value)
		}
	}
	return append(values, e.pendingArgs()...)
}

func (e *serverEditor) editArguments(c *ui.Context) {
	widgets.FormSection(c, "启动参数", "按列表顺序传入。空格和空参数会保留，无需在路径两侧加引号。")
	if len(e.arguments) > 0 {
		widgets.Checked(c, "显示参数值（可能包含密钥）", &e.showArgs)
	}
	for i := range e.arguments {
		a := &e.arguments[i]
		k := c.Key(a.id)
		label := fmt.Sprintf("参数 %d", i+1)
		if a.removed {
			widgets.SheetLink(k, "撤销移除"+label, "保存时移除", func() { a.removed = false })
			continue
		}
		widgets.Row(k, 48).Gap(6).Children(func() {
			widgets.Label(c, widgets.Number(i+1), 13, widgets.Body).Width(22)
			input := widgets.Flex(ui.TextInput(k.Key("arg"), &a.value).Placeholder(i18n.T("空参数")).Label(i18n.T(label))).
				Height(36).PaddingX(8).Border(1, widgets.Line).Background(widgets.Soft).Radius(widgets.Tokens.Sizes.CornerRadius)
			if !e.showArgs {
				input.Password()
			}
			move := func(j int) {
				e.arguments[i], e.arguments[j] = e.arguments[j], e.arguments[i]
			}
			widgets.Quick(k, "up", "上移"+label, func() { move(i - 1) }).Disabled(i == 0)
			widgets.Quick(k, "down", "下移"+label, func() { move(i + 1) }).Disabled(i+1 == len(e.arguments))
			widgets.Quick(k, "trash", "移除"+label, func() { a.removed = true })
		})
	}
	if e.batchArgs || e.lines != "" {
		widgets.Area(c, "启动参数   /   每行一个", &e.lines, 96)
		widgets.Label(c, "批量输入为明文，含密钥的参数请单独添加。", 13, widgets.Body).MarginTop(5)
	}
	widgets.Row(c, 46).Gap(8).Children(func() {
		if e.lines != "" {
			widgets.Button(c, "拆分为独立参数", false, func() {
				e.addArguments(e.pendingArgs()...)
				e.lines, e.batchArgs = "", false
			})
			return
		}
		widgets.IconButton(c, "plus", "添加参数", false, func() {
			e.addArguments("")
			e.batchArgs = false
		})
		if !e.batchArgs {
			widgets.Button(c, "批量追加", false, func() { e.batchArgs = true })
		}
	})
}
