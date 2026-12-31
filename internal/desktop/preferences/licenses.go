package preferences

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type licenseCatalog struct {
	names []string
	text  map[string]string
}

// The EXE and the ZIP share the module boundaries in THIRD-PARTY.txt.
var licenses = sync.OnceValues(func() (licenseCatalog, error) {
	reader, err := gzip.NewReader(bytes.NewReader(assets.Licenses))
	if err != nil {
		return licenseCatalog{}, err
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return licenseCatalog{}, err
	}
	catalog := licenseCatalog{text: make(map[string]string)}
	contents := strings.ReplaceAll(string(data), "\r\n", "\n")
	for section := range strings.SplitSeq(strings.TrimPrefix(contents, "==== "), "\n==== ") {
		name, text, ok := strings.Cut(section, " ====\n")
		if !ok || name == "" || strings.TrimSpace(text) == "" || catalog.text[name] != "" {
			return licenseCatalog{}, errors.New("invalid license section")
		}
		catalog.names = append(catalog.names, name)
		catalog.text[name] = strings.TrimSpace(text)
	}
	return catalog, nil
})

func (d *Editor) showLicenses() {
	catalog, err := licenses()
	if err != nil {
		d.Tell("无法读取内置许可")
		return
	}
	options := widgets.Values(catalog.names)
	var selected string
	var paragraphs []string
	selectLicense := func(name string) {
		selected = name
		paragraphs = strings.Split(catalog.text[name], "\n\n")
	}
	selectLicense(catalog.names[0])
	d.Host.PromptSheet(&core.Sheet{Title: "开源许可", Width: 600, FullBody: func(c *ui.Context) {
		widgets.Row(c, 54).Gap(10).Children(func() {
			widgets.Flex(widgets.SelectValue(c, "许可组件", selected, options, selectLicense))
			widgets.IconButton(c, "copy", "复制全文", false, func() { d.CopyText(catalog.text[selected]) })
		})
		widgets.Rule(c)
		// Some modules include dozens of licenses. Only shape visible paragraphs.
		widgets.List(c.Key(selected), nil, len(paragraphs), func(i int) {
			text := paragraphs[i]
			if strings.HasSuffix(selected, "(MIT)") {
				text = strings.ReplaceAll(text, "\n", " ")
			}
			ui.Text(c, text).FillWidth().Font(c.Theme().Font).FontSize(14).
				LineHeight(1.5).TextColor(widgets.Ink).PaddingY(7).Selectable()
		})
	}})
}
