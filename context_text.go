package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func promptQuery(p contextPoint) url.Values {
	return url.Values{"id": {routeKey(p.ID)}, "day": {p.Time.In(gateway.HistoryZone()).Format(time.DateOnly)}}
}

func readPart(ctx context.Context, run *localGateway, p contextPoint, kind string, item int) (gateway.PromptText, error) {
	if run != nil {
		if text, ok := run.server.PromptText(p.ID, kind, item >= 0); ok {
			return text, nil
		}
	}
	q := promptQuery(p)
	q.Set("kind", kind)
	if item >= 0 {
		q.Set("item", strconv.Itoa(item))
	}
	var text gateway.PromptText
	err := management.Call(ctx, "context/text", q, nil, &text)
	return text, err
}

func readReply(ctx context.Context, run *localGateway, p contextPoint) (gateway.PromptReply, error) {
	if run != nil {
		if from, data, cut, ok := run.server.ReplyBody(p.ID); ok {
			if pieces, truncated, ok := gateway.ReplyPieces(from, data, cut); ok {
				return gateway.PromptReply{ID: p.ID, Pieces: pieces, Cut: truncated, From: "memory"}, nil
			}
		}
	}
	var reply gateway.PromptReply
	err := management.Call(ctx, "context/reply", promptQuery(p), nil, &reply)
	return reply, err
}

type pieceBlock struct {
	title, text string
	picture     ui.ImageSource
	note        string
	expanded    bool
	whole       string
}

var pieceRoles = map[string]string{
	"system": "系统", "user": "用户", "assistant": "助手", "thinking": "思考", "call": "工具调用", "result": "工具结果",
	"tool": "工具定义", "image": "图片", "sealed": "加密内容",
}

// Decode only inline image data from the selected message. Keep layout
// work for a large transcript bounded to the blocks the reader requested.
func inlinePicture(src string) ui.ImageSource {
	meta, data, ok := strings.Cut(src, ",")
	if !ok || !strings.HasPrefix(meta, "data:image/") || !strings.HasSuffix(meta, ";base64") || len(data) > 24<<20 {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil
	}
	info, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || info.Width <= 0 || info.Height <= 0 || info.Width > 16384 || info.Height > 16384 || info.Width*info.Height > 16<<20 {
		return nil
	}
	pic, _ := ui.DecodeImage(b)
	return pic
}
func textBlocks(pieces []gateway.PromptPiece) []pieceBlock {
	var blocks []pieceBlock
	for _, p := range pieces {
		header := strings.TrimSpace(fallback(pieceRoles[p.Role], p.Role) + "   " + p.Name)
		note := ""
		if p.Size > 0 || p.Role == "sealed" {
			note = "供应商加密内容，" + number(p.Size) + " 字节"
		}
		t := p.Text
		var picture ui.ImageSource
		if p.Src != "" || p.Role == "image" {
			picture = inlinePicture(p.Src)
			if picture == nil {
				note = "此图片无法预览"
			}
		}
		block := pieceBlock{title: header, note: note, picture: picture, whole: t}
		if t == "" {
			if note == "" && picture == nil {
				block.note = "空内容"
			}
			blocks = append(blocks, block)
		}
		for t != "" {
			n := min(len(t), 4096)
			if n < len(t) {
				for n > 0 && !utf8.RuneStart(t[n]) {
					n--
				}
				if line := strings.LastIndexByte(t[:n], '\n'); line > n/2 {
					n = line + 1
				}
			}
			block.text = t[:n]
			blocks = append(blocks, block)
			t, block = t[n:], pieceBlock{}
		}
	}
	return blocks
}

func (d *desktop) showBlocks(c *ui.Context, blocks []pieceBlock, limit *int) {
	n := min(max(*limit, 5), len(blocks))
	for i := range blocks[:n] {
		part := &blocks[i]
		if part.title != "" {
			row(c, 38).Gap(10).Children(func() {
				flex(label(c, part.title, 14, body)).FontWeight(650).Tooltip(part.title)
				if part.whole != "" {
					action(c, "复制片段 "+strconv.Itoa(i), func() { d.copyText(part.whole) }).Padding(6).Children(func() {
						label(c, "复制", 13, body)
					})
				}
			})
		}
		if part.note != "" {
			label(c, part.note, 14, body).MarginBottom(12)
		}
		if part.picture != nil {
			w, h := ui.ImageSize(part.picture)
			key := "正文图片 " + strconv.Itoa(i)
			view := ui.Image(c.Key(key), part.picture).Label(key).FillWidth().MaxWidth(w).AspectRatio(w / max(1, h)).Fit(ui.Contain).MarginBottom(12)
			if !part.expanded {
				view.MaxHeight(210)
			}
			if h > 210 {
				view.Cursor(ui.CursorPointer).Tooltip("点击切换图片大小").OnClick(func() { part.expanded = !part.expanded })
			}
		}
		if part.text != "" {
			paragraph(c, part.text)
		}
	}
	if n < len(blocks) {
		button(c, "继续阅读", false, func() { *limit = n + 8 }).MarginBottom(14)
	}
	if len(blocks) == 0 {
		empty(c, "这条记录没有可显示的正文")
	}
}

func promptSource(from string) string {
	if from == "archive" {
		return "请求归档"
	}
	return "最近请求"
}

func promptItemName(e gateway.PromptEntry) string {
	switch e.Tag {
	case "turn":
		return "第 " + e.Name + " 轮"
	case "turns":
		return "更早的 " + number(e.N) + " 轮对话"
	case "more":
		return "其他 " + number(e.N) + " 项"
	case "mcp":
		return "MCP · " + e.Name
	}
	return fallback(e.Name, display(e.Tag))
}

// The grid's items can be a summary of hundreds of earlier turns. The
// reader's complete list has its own indices. Match the displayed item by
// name and tag before requesting any body.
func promptSelection(items []gateway.PromptEntry, part gateway.PromptPart, pick int) int {
	if pick >= 0 && pick < len(part.Items) {
		want := part.Items[pick]
		if want.Tag == "more" || want.Tag == "turns" {
			return -1
		}
		for i, it := range items {
			if it.Name == want.Name && it.Tag == want.Tag {
				return i
			}
		}
		return -1
	}
	if len(items) == 1 {
		return 0
	}
	return -1
}

type promptBody struct {
	blocks []pieceBlock
	from   string
	cut    bool
}

func (b *promptBody) copyText() string {
	var text strings.Builder
	for _, part := range b.blocks {
		if part.whole == "" {
			continue
		}
		if text.Len() > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(part.whole)
	}
	return text.String()
}

type promptReader struct {
	point                   contextPoint
	part                    gateway.PromptPart
	items                   []gateway.PromptEntry
	listIssue               string
	list                    ui.ListState
	selected                int
	term                    string
	reply                   bool
	request, response       dataset[promptBody]
	readLimit, replyLimit   int
	readScroll, replyScroll ui.ScrollState
}

func (d *desktop) openPromptReply(p contextPoint) {
	reader := &promptReader{point: p, selected: -1, reply: true}
	d.promptSheet(reader.sheet(d))
}

func (d *desktop) openPromptPart(p contextPoint, part gateway.PromptPart) {
	d.openPromptItem(p, part, -1)
}

func (d *desktop) openPromptItem(p contextPoint, part gateway.PromptPart, pick int) {
	run := d.running
	d.prepare(partNames[part.Kind], func(ctx context.Context) (*sheet, error) {
		list, err := readPart(ctx, run, p, part.Kind, -1)
		r := &promptReader{point: p, part: part, selected: -1}
		if err != nil {
			r.listIssue = errorText(err)
			for _, it := range part.Items {
				r.items = append(r.items, promptEntry(it))
			}
		} else {
			r.items = list.Items
			r.selected = promptSelection(r.items, part, pick)
		}
		return r.sheet(d), nil
	})
}

func (r *promptReader) sheet(d *desktop) *sheet {
	return &sheet{
		title: "请求 #" + routeKey(r.point.ID) + "   ·   " + r.point.Time.Local().Format("01/02 15:04:05"),
		width: 860,
		opened: func() {
			if r.selected >= 0 {
				r.list.ScrollTo(r.selected, ui.Center)
			}
			r.load(d)
		},
		dismiss: func() {
			discardData(&r.request)
			discardData(&r.response)
		},
		fullBody: func(c *ui.Context) { r.render(c, d) },
	}
}

func (r *promptReader) load(d *desktop) {
	run := d.running
	if r.reply {
		loadData(d, &r.response, false, func(ctx context.Context) (*promptBody, error) {
			x, err := readReply(ctx, run, r.point)
			if err != nil {
				return nil, err
			}
			return &promptBody{blocks: textBlocks(x.Pieces), from: x.From, cut: x.Cut}, nil
		})
		return
	}
	i := r.selected
	if i < 0 || i >= len(r.items) || r.listIssue != "" {
		return
	}
	want := r.items[i]
	loadData(d, &r.request, false, func(ctx context.Context) (*promptBody, error) {
		out, err := readPart(ctx, run, r.point, r.part.Kind, i)
		if err != nil {
			return nil, err
		}
		if i >= len(out.Items) || out.Items[i].Name != want.Name || out.Items[i].Tag != want.Tag {
			return nil, errors.New("片段列表已变化，请重新打开分类")
		}
		return &promptBody{blocks: textBlocks(out.Items[i].Pieces), from: out.From}, nil
	})
}

func (r *promptReader) render(c *ui.Context, d *desktop) {
	hasPart := r.part.Kind != ""
	current := &r.request
	if r.reply {
		current = &r.response
	}
	row(c, 58).Gap(7).Children(func() {
		if hasPart {
			segment(c, "查看提示片段", partNames[r.part.Kind], !r.reply, func() { r.reply = false; r.load(d) })
			segment(c, "切换模型回复", "模型回复", r.reply, func() { r.reply = true; r.load(d) })
		} else {
			heading(c, "模型回复")
		}
		ui.Spacer(c)
		if !r.reply {
			label(c, number(r.part.Tokens)+" Token", 14, body)
		}
		if v := current.data; v != nil {
			label(c, promptSource(v.from), 13, body).MarginX(6)
			for _, part := range v.blocks {
				if part.whole != "" {
					action(c, "复制正文", func() { d.copyText(v.copyText()) }).Padding(6).Children(func() { label(c, "复制正文", 14, ink) })
					break
				}
			}
		}
	})
	rule(c)
	ui.Row(c).FillWidth().MinHeight(0).Grow(1).Basis(0).Gap(18).Children(func() {
		if !r.reply && r.listIssue == "" && (len(r.items) > 1 || r.selected < 0 && len(r.items) > 0) {
			r.entries(c, d)
			ui.Box(c).Width(1).FillHeight().Background(line)
		}
		flex(ui.Column(c)).FillHeight().Children(func() {
			switch {
			case !r.reply && r.listIssue == magpieapi.HiddenRequestIssue || current.issue == magpieapi.HiddenRequestIssue:
				ui.Box(c).Height(22)
				paragraph(c, magpieapi.HiddenRequestIssue)
				button(c, "打开隐私设置", false, func() {
					d.promptSheet(nil)
					d.openSettings("隐私与安全")
					d.settingsFilter = "请求正文"
				})
			case !r.reply && r.listIssue != "":
				ui.Box(c).Height(22)
				paragraph(c, r.listIssue)
			case !r.reply && r.selected < 0:
				if len(r.items) == 0 {
					empty(c, "这项分类中没有内容")
				} else {
					empty(c, "选择左侧片段查看正文")
				}
			case current.busy:
				empty(c, "正在读取正文…")
			case current.issue != "":
				ui.Box(c).Height(22)
				paragraph(c, current.issue)
				button(c, "重试", false, func() { r.load(d) })
			case current.data != nil:
				scroll, limit := &r.readScroll, &r.readLimit
				if r.reply {
					scroll, limit = &r.replyScroll, &r.replyLimit
				}
				if !r.reply {
					name := promptItemName(r.items[r.selected])
					row(c, 46).Gap(12).Children(func() {
						flex(label(c, name, 16, ink)).FontWeight(670).Tooltip(name)
						label(c, number(r.items[r.selected].Tokens)+" Token", 13, body)
					})
				}
				view := current.data
				ui.Scroll(c.Key("正文" + strconv.FormatBool(r.reply))).TrackScroll(scroll).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
					ui.Column(c).FillWidth().Shrink(0).PaddingY(15).Children(func() {
						if view.cut {
							paragraph(c, "只保留了回复的开头。")
						}
						d.showBlocks(c, view.blocks, limit)
					})
				})
			}
		})
	})
}

func (r *promptReader) entries(c *ui.Context, d *desktop) {
	ui.Column(c).Width(196).FillHeight().PaddingY(12).Gap(10).Children(func() {
		if len(r.items) > 8 {
			searchField(c, "查找片段", &r.term, "查找片段").FillWidth().Label("查找片段").OnChange(func() { r.list.ScrollTo(0, ui.Start) })
		}
		var indices []int
		for i, it := range r.items {
			if r.term == "" || matches(r.term, promptItemName(it), it.Tag) {
				indices = append(indices, i)
			}
		}
		if len(indices) == 0 {
			empty(c, "没有匹配的片段")
			return
		}
		ui.List(c.Key("提示片段"), &r.list, len(indices), func(j int) {
			i := indices[j]
			item := r.items[i]
			name := promptItemName(item)
			b := action(c, "读取片段 "+strconv.Itoa(i), func() {
				if r.selected != i {
					discardData(&r.request)
					r.selected = i
					r.readScroll.Y = 0
					r.readLimit = 0
				}
				r.load(d)
			}).FillWidth().Height(54).PaddingX(8).Tooltip(name)
			if i == r.selected {
				b.Background(shade)
			}
			b.Children(func() {
				flex(ui.Column(c)).Gap(4).Children(func() {
					label(c, name, 14, ink)
					label(c, shortNum(item.Tokens)+" Token", 13, body)
				})
			})
		}).FillWidth().Grow(1).Basis(0).MinHeight(0)
	})
}
