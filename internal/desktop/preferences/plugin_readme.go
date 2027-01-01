package preferences

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Give ordinary README files some hierarchy in the native view. Everything
// remains selectable text, including HTML and image URLs. Never load a
// remote badge, execute markup or let a package create arbitrary buttons.
type pluginDocument struct {
	page   *plugin.Page
	raw    bool
	blocks []pluginBlock
}

type pluginBlock struct {
	kind, text string
}

func readmeBlocks(src string) []pluginBlock {
	var blocks []pluginBlock
	var buf strings.Builder
	fence := ""
	flush := func() {
		if buf.Len() != 0 {
			blocks = append(blocks, pluginBlock{fence, strings.TrimSuffix(buf.String(), "\n")})
			buf.Reset()
		}
	}
	for src != "" {
		// Bound the number of elements even for a huge list of headings.
		if len(blocks) >= 200 {
			return append(blocks, pluginBlock{"", src})
		}
		line, rest, _ := strings.Cut(src, "\n")
		src = rest
		line = strings.TrimSuffix(line, "\r")
		if fence != "" {
			if strings.TrimSpace(line) == fence {
				flush()
				fence = ""
				continue
			}
		} else if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			flush()
			fence = line[:3]
			continue
		} else if heading := strings.TrimLeft(line, "#"); len(heading) < len(line) && strings.HasPrefix(heading, " ") && len(line)-len(heading) <= 6 {
			flush()
			blocks = append(blocks, pluginBlock{"heading", strings.TrimSpace(heading)})
			continue
		} else if strings.TrimSpace(line) == "" {
			flush()
			continue
		} else if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			line = "• " + line[2:]
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	flush()
	return blocks
}

func (doc *pluginDocument) render(c *ui.Context, page *plugin.Page) {
	if doc.page != page {
		*doc = pluginDocument{page: page, blocks: readmeBlocks(page.Readme)}
	}
	if len(doc.blocks) == 0 {
		widgets.Paragraph(c, "插件没有提供说明")
		return
	}
	widgets.Row(c, 48).Gap(8).Children(func() {
		widgets.Heading(c, "插件说明")
		widgets.Flex(ui.Box(c))
		if !page.Updated.IsZero() {
			widgets.Label(c, page.Updated.Local().Format("2006-01-02"), 12, widgets.Body)
		}
		label := "查看原文"
		if doc.raw {
			label = "阅读模式"
		}
		widgets.Button(c, label, false, func() { doc.raw = !doc.raw })
	})
	if doc.raw {
		widgets.Paragraph(c, page.Readme)
		return
	}
	for _, block := range doc.blocks {
		t := ui.Text(c, block.text).FillWidth().TextColor(widgets.Ink).Selectable().LineHeight(1.55).Font(c.Theme().Font).FontSize(14).MarginBottom(10)
		switch block.kind {
		case "heading":
			t.FontSize(16).FontWeight(650).MarginTop(6)
		case "```", "~~~":
			t.Background(widgets.Soft).Padding(10).Radius(6).Font(widgets.Tokens.Font.Mo).FontSize(13)
		}
	}
}
