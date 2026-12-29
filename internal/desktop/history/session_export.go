package history

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Session titles are user input. A numeric prefix also disambiguates equal
// titles and keeps the selected catalog order in the extracted folder.
func markdownName(i int, s sessions.Session) string {
	title := []rune(widgets.SessionName(s))
	title = title[:min(48, len(title))]
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("\\/:*?\"<>|", r) {
			return '-'
		}
		return r
	}, string(title))
	return fmt.Sprintf("%03d-%s.md", i+1, strings.TrimRight(name, ". "))
}

// Resolve each ID again through the same reader as a single export. Hold
// only one document in memory and publish the ZIP after the last one.
func writeSessionArchive(ctx context.Context, list []sessions.Session, said bool, path string, progress func(int)) error {
	if len(list) == 0 {
		return errors.New("请先选择会话")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".relayouter-sessions-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	archive := zip.NewWriter(tmp)
	for i, s := range list {
		data, err := sessionMarkdown(ctx, s, said)
		if err != nil {
			return fmt.Errorf("第 %d 个会话读取失败，%w", i+1, err)
		}
		header := &zip.FileHeader{Name: markdownName(i, s), Method: zip.Deflate, Modified: s.Last}
		header.SetMode(0600)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err = entry.Write(data); err != nil {
			return err
		}
		if progress != nil {
			progress(i + 1)
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (d *Browser) exportSessions(list []sessions.Session) {
	said := true
	done := 0
	sheet := &core.Sheet{Title: "批量导出会话", Submit: "选择保存位置"}
	sheet.Body = func(c *ui.Context) {
		if sheet.SubmitLocal == nil {
			widgets.KeyValue(c, "正在导出", fmt.Sprintf("%d / %d", done, len(list)))
			widgets.Meter(c, float64(done)/float64(len(list)), 5)
			return
		}
		widgets.KeyValue(c, "已选会话", widgets.Number(len(list)))
		widgets.Paragraph(c, "每个会话保存为一份 Markdown 文件，按列表顺序打包为 ZIP。")
		ui.Checkbox(c.Key("仅导出对话消息"), &said, "仅导出对话消息").MarginTop(18)
		if !said {
			widgets.Paragraph(c, "包含已记录的工具调用、工具结果、思考和上下文。")
		}
	}
	sheet.SubmitLocal = func() {
		if d.Win == nil || len(list) == 0 || sheet.SubmitLocal == nil {
			return
		}
		ctx, cancel := context.WithCancel(d.Ctx)
		retry := sheet.SubmitLocal
		sheet.SubmitLocal, sheet.Dismiss = nil, cancel
		done = 0
		sheet.Issue = ""
		onlySaid := said
		go func() {
			name := "Relayouter-" + time.Now().Format("20060102-150405") + ".zip"
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: "保存会话压缩包", DefaultPath: name, Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
			if err == nil && path != "" {
				var updated time.Time
				err = writeSessionArchive(ctx, list, onlySaid, path, func(n int) {
					if time.Since(updated) < 100*time.Millisecond && n < len(list) {
						return
					}
					updated = time.Now()
					d.Win.Update(func() { done = n })
				})
			}
			if ctx.Err() != nil {
				return
			}
			d.Win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				cancel()
				sheet.SubmitLocal, sheet.Dismiss = retry, nil
				switch {
				case err != nil:
					sheet.Issue = core.ErrorText(err)
				case path != "":
					d.Host.PromptSheet(nil)
					d.Tell(fmt.Sprintf("已导出 %d 个会话到 %s", len(list), filepath.Base(path)))
				}
			})
		}()
	}
	d.Host.PromptSheet(sheet)
}
