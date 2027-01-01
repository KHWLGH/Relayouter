package inspector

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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func promptQuery(p ContextPoint) url.Values {
	return url.Values{"id": {RouteKey(p.ID)}, "day": {p.Time.In(gateway.HistoryZone()).Format(time.DateOnly)}}
}

func ReadPart(ctx context.Context, run *core.LocalGateway, p ContextPoint, kind string, item int) (gateway.PromptText, error) {
	if run != nil {
		if text, ok := run.Server.PromptText(p.ID, kind, item >= 0); ok {
			return text, nil
		}
	}
	q := promptQuery(p)
	q.Set("kind", kind)
	if item >= 0 {
		q.Set("item", strconv.Itoa(item))
	}
	var text gateway.PromptText
	err := magpieapi.Local.Call(ctx, "context/text", q, nil, &text)
	return text, err
}

func readReply(ctx context.Context, run *core.LocalGateway, p ContextPoint) (gateway.PromptReply, error) {
	if run != nil {
		if from, data, cut, ok := run.Server.ReplyBody(p.ID); ok {
			if pieces, truncated, ok := gateway.ReplyPieces(from, data, cut); ok {
				return gateway.PromptReply{ID: p.ID, Pieces: pieces, Cut: truncated, From: "memory"}, nil
			}
		}
	}
	var reply gateway.PromptReply
	err := magpieapi.Local.Call(ctx, "context/reply", promptQuery(p), nil, &reply)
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

func TextBlocks(pieces []gateway.PromptPiece) []pieceBlock {
	var blocks []pieceBlock
	for _, p := range pieces {
		header := strings.TrimSpace(widgets.Fallback(pieceRoles[p.Role], p.Role) + "   " + p.Name)
		note := ""
		if p.Size > 0 || p.Role == "sealed" {
			note = "供应商加密内容，" + widgets.Number(p.Size) + " 字节"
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

func (d *Inspector) showBlocks(c *ui.Context, blocks []pieceBlock, limit *int) {
	n := min(max(*limit, 5), len(blocks))
	for i := range blocks[:n] {
		part := &blocks[i]
		if part.title != "" {
			widgets.Row(c, 38).Gap(10).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, part.title, 14, widgets.Body)).FontWeight(650), part.title)
				if part.whole != "" {
					widgets.Action(c, "复制片段 "+strconv.Itoa(i), func() { d.CopyText(part.whole) }).Padding(6).Children(func() {
						widgets.Label(c, "复制", 13, widgets.Body)
					})
				}
			})
		}
		if part.note != "" {
			widgets.Label(c, part.note, 14, widgets.Body).MarginBottom(12)
		}
		if part.picture != nil {
			w, h := ui.ImageSize(part.picture)
			key := "正文图片 " + strconv.Itoa(i)
			view := ui.Image(c.Key(key), part.picture).Label(i18n.T(key)).FillWidth().MaxWidth(w).AspectRatio(w / max(1, h)).Fit(ui.Contain).MarginBottom(12)
			if !part.expanded {
				view.MaxHeight(210)
			}
			if h > 210 {
				widgets.Tip(c, view.Cursor(ui.CursorPointer), "点击切换图片大小").OnClick(func() { part.expanded = !part.expanded })
			}
		}
		if part.text != "" {
			widgets.Paragraph(c, part.text)
		}
	}
	if n < len(blocks) {
		widgets.Button(c, "继续阅读", false, func() { *limit = n + 8 }).MarginBottom(14)
	}
	if len(blocks) == 0 {
		widgets.Empty(c, "这条记录没有可显示的正文")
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
		return i18n.F("第 %s 轮", e.Name)
	case "turns":
		return i18n.F("更早的 %s 轮对话", widgets.Number(e.N))
	case "more":
		return i18n.F("其他 %s 项", widgets.Number(e.N))
	case "mcp":
		return "MCP " + e.Name
	}
	return widgets.Fallback(e.Name, widgets.Display(e.Tag))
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

type PromptBody struct {
	Blocks []pieceBlock
	From   string
	cut    bool
}

func (b *PromptBody) copyText() string {
	var text strings.Builder
	for _, part := range b.Blocks {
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

type PromptReader struct {
	Point                   ContextPoint
	Part                    gateway.PromptPart
	Items                   []gateway.PromptEntry
	listIssue               string
	list                    ui.ListState
	Selected                int
	term                    string
	Reply                   bool
	Request, Response       core.Dataset[PromptBody]
	readLimit, replyLimit   int
	ReadScroll, ReplyScroll ui.ScrollState
}

func (d *Inspector) OpenPromptReply(p ContextPoint) {
	reader := &PromptReader{Point: p, Selected: -1, Reply: true}
	d.Host.PromptSheet(reader.Sheet(d))
}

func (d *Inspector) openPromptPart(p ContextPoint, part gateway.PromptPart) {
	d.openPromptItem(p, part, -1)
}

func (d *Inspector) openPromptItem(p ContextPoint, part gateway.PromptPart, pick int) {
	run := d.Running
	d.Host.Prepare(partNames[part.Kind], func(ctx context.Context) (*core.Sheet, error) {
		list, err := ReadPart(ctx, run, p, part.Kind, -1)
		r := &PromptReader{Point: p, Part: part, Selected: -1}
		if err != nil {
			r.listIssue = core.ErrorText(err)
			for _, it := range part.Items {
				r.Items = append(r.Items, promptEntry(it))
			}
		} else {
			r.Items = list.Items
			r.Selected = promptSelection(r.Items, part, pick)
		}
		return r.Sheet(d), nil
	})
}

func (r *PromptReader) Sheet(d *Inspector) *core.Sheet {
	return &core.Sheet{
		Title: "请求 #" + RouteKey(r.Point.ID) + "  " + r.Point.Time.In(widgets.DisplayZone()).Format("01/02 15:04:05"),
		Width: 860,
		Opened: func() {
			if r.Selected >= 0 {
				r.list.ScrollTo(r.Selected, ui.Center)
			}
			r.load(d)
		},
		Dismiss: func() {
			core.DiscardData(&r.Request)
			core.DiscardData(&r.Response)
		},
		FullBody: func(c *ui.Context) { r.render(c, d) },
	}
}

func (r *PromptReader) load(d *Inspector) {
	run := d.Running
	if r.Reply {
		core.LoadData(d.Runtime, &r.Response, false, func(ctx context.Context) (*PromptBody, error) {
			x, err := readReply(ctx, run, r.Point)
			if err != nil {
				return nil, err
			}
			return &PromptBody{Blocks: TextBlocks(x.Pieces), From: x.From, cut: x.Cut}, nil
		})
		return
	}
	i := r.Selected
	if i < 0 || i >= len(r.Items) || r.listIssue != "" {
		return
	}
	want := r.Items[i]
	core.LoadData(d.Runtime, &r.Request, false, func(ctx context.Context) (*PromptBody, error) {
		out, err := ReadPart(ctx, run, r.Point, r.Part.Kind, i)
		if err != nil {
			return nil, err
		}
		if i >= len(out.Items) || out.Items[i].Name != want.Name || out.Items[i].Tag != want.Tag {
			return nil, errors.New("片段列表已变化，请重新打开分类")
		}
		return &PromptBody{Blocks: TextBlocks(out.Items[i].Pieces), From: out.From}, nil
	})
}

func (r *PromptReader) render(c *ui.Context, d *Inspector) {
	hasPart := r.Part.Kind != ""
	current := &r.Request
	if r.Reply {
		current = &r.Response
	}
	widgets.Row(c, 58).Gap(7).Children(func() {
		if hasPart {
			widgets.Segment(c, "查看提示片段", partNames[r.Part.Kind], !r.Reply, func() { r.Reply = false; r.load(d) })
			widgets.Segment(c, "切换模型回复", "模型回复", r.Reply, func() { r.Reply = true; r.load(d) })
		} else {
			widgets.Heading(c, "模型回复")
		}
		ui.Spacer(c)
		if !r.Reply {
			widgets.Label(c, widgets.Number(r.Part.Tokens)+" Token", 14, widgets.Body)
		}
		if v := current.Data; v != nil {
			widgets.Label(c, promptSource(v.From), 13, widgets.Body).MarginX(6)
			for _, part := range v.Blocks {
				if part.whole != "" {
					widgets.Action(c, "复制正文", func() { d.CopyText(v.copyText()) }).Padding(6).Children(func() { widgets.Label(c, "复制正文", 14, widgets.Ink) })
					break
				}
			}
		}
	})
	widgets.Rule(c)
	ui.Row(c).FillWidth().MinHeight(0).Grow(1).Basis(0).Gap(18).Children(func() {
		if !r.Reply && r.listIssue == "" && (len(r.Items) > 1 || r.Selected < 0 && len(r.Items) > 0) {
			r.entries(c, d)
			ui.Box(c).Width(1).FillHeight().Background(widgets.Line)
		}
		widgets.Flex(ui.Column(c)).FillHeight().Children(func() {
			switch {
			case !r.Reply && r.listIssue == magpieapi.HiddenRequestIssue || current.Issue == magpieapi.HiddenRequestIssue:
				ui.Box(c).Height(22)
				widgets.Paragraph(c, magpieapi.HiddenRequestIssue)
				widgets.Button(c, "打开隐私设置", false, func() {
					d.Host.PromptSheet(nil)
					d.Host.FindSetting("隐私与安全", "请求正文")
				})
			case !r.Reply && r.listIssue != "":
				ui.Box(c).Height(22)
				widgets.Paragraph(c, r.listIssue)
			case !r.Reply && r.Selected < 0:
				if len(r.Items) == 0 {
					widgets.Empty(c, "这项分类中没有内容")
				} else {
					widgets.Empty(c, "选择左侧片段查看正文")
				}
			case current.Busy:
				widgets.Empty(c, "正在读取正文…")
			case current.Issue != "":
				ui.Box(c).Height(22)
				widgets.Paragraph(c, current.Issue)
				widgets.Button(c, "重试", false, func() { r.load(d) })
			case current.Data != nil:
				scroll, limit := &r.ReadScroll, &r.readLimit
				if r.Reply {
					scroll, limit = &r.ReplyScroll, &r.replyLimit
				}
				if !r.Reply {
					name := promptItemName(r.Items[r.Selected])
					widgets.Row(c, 46).Gap(12).Children(func() {
						widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 16, widgets.Ink)).FontWeight(670), name)
						widgets.Label(c, widgets.Number(r.Items[r.Selected].Tokens)+" Token", 13, widgets.Body)
					})
				}
				view := current.Data
				widgets.Scroll(c.Key("正文" + strconv.FormatBool(r.Reply))).TrackScroll(scroll).Children(func() {
					ui.Column(c).FillWidth().Shrink(0).PaddingY(15).Children(func() {
						if view.cut {
							widgets.Paragraph(c, "只保留了回复的开头。")
						}
						d.showBlocks(c, view.Blocks, limit)
					})
				})
			}
		})
	})
}

func (r *PromptReader) entries(c *ui.Context, d *Inspector) {
	ui.Column(c).Width(196).FillHeight().PaddingY(12).Gap(10).Children(func() {
		if len(r.Items) > 8 {
			widgets.SearchField(c, "查找片段", &r.term, "查找片段").FillWidth().Label(i18n.T("查找片段")).OnChange(func() { r.list.ScrollTo(0, ui.Start) })
		}
		var indices []int
		for i, it := range r.Items {
			if r.term == "" || widgets.Matches(r.term, promptItemName(it), it.Tag) {
				indices = append(indices, i)
			}
		}
		if len(indices) == 0 {
			widgets.Empty(c, "没有匹配的片段")
			return
		}
		widgets.List(c.Key("提示片段"), &r.list, len(indices), func(j int) {
			i := indices[j]
			item := r.Items[i]
			name := promptItemName(item)
			b := widgets.Tip(c, widgets.Action(c, "读取片段 "+strconv.Itoa(i), func() {
				if r.Selected != i {
					core.DiscardData(&r.Request)
					r.Selected = i
					r.ReadScroll.Y = 0
					r.readLimit = 0
				}
				r.load(d)
			}).FillWidth().Height(54).PaddingX(8), name)
			if i == r.Selected {
				b.Background(widgets.Shade)
			}
			b.Children(func() {
				widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
					widgets.Label(c, name, 14, widgets.Ink)
					widgets.Label(c, widgets.ShortNum(item.Tokens)+" Token", 13, widgets.Body)
				})
			})
		})
	})
}
