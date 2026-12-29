package inspector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Retain only enough metadata to ask the embedded server for the selected
// call. Bodies and headers never become part of history or the index.
type callRef struct {
	id      uint64
	route   int64
	at      time.Time
	archive string
}

// The ring restarts at one. A route and its start time also have to
// agree for a lookup that began in the persisted request list.
func (ref callRef) matches(call gateway.Call) bool {
	return ref.route == call.Route && (ref.id == 0 || ref.id == call.ID) && ref.at.Equal(call.Time)
}

type recentSummary struct {
	ref                 callRef
	model, name, status string
}

func (d *Inspector) OpenRecentCalls() {
	run := d.Running
	d.Host.Prepare("最近调用", func(ctx context.Context) (*core.Sheet, error) {
		var rows []recentSummary
		if run != nil && run.Server != nil {
			for _, call := range run.Server.Recent() {
				rows = append(rows, recentSummary{
					ref:   callRef{id: call.ID, route: call.Route, at: call.Time, archive: call.Archive},
					model: call.Model, name: widgets.ContextAgentName(call.Agent), status: traceStatus(call.Status, true, call.Canceled),
				})
			}
		}
		return &core.Sheet{Title: "最近调用", Width: 720, Body: func(c *ui.Context) {
			if len(rows) == 0 {
				message := "内置网关暂无已完成的调用"
				if run == nil {
					message = "最近调用由运行网关的进程保存。可从请求路由查看已落盘的记录和归档。"
				}
				widgets.Paragraph(c, message)
			}
			widgets.LinkRow(c, "历史路由", "按日期查看", func() {
				d.Host.PromptSheet(nil)
				d.Host.Navigate(core.Location{Section: "02-Requests", Sub: "请求路由", Query: d.Query, RouteDate: time.Now().In(gateway.HistoryZone())})
			})
			for _, row := range rows {
				name := row.ref.at.In(widgets.DisplayZone()).Format("15:04:05") + "  ·  " + row.name
				widgets.LinkRow(c.Key(fmt.Sprint(row.ref.id)), name, row.model+"  ·  "+row.status, func() {
					if run != d.Running {
						d.OpenRecentCalls()
						return
					}
					d.openCall(row.ref)
				})
			}
		}}, ctx.Err()
	})
}

type callDocument struct {
	ref             callRef
	parts           [3][]pieceBlock
	hidden, archive bool
}

func wirePart(name, text string, cut bool) []pieceBlock {
	if text == "" {
		return nil
	}
	if cut {
		name += "  ·  仅保留开头"
	}
	return TextBlocks([]gateway.PromptPiece{{Role: name, Text: text}})
}

func headerPart(headers any) []pieceBlock {
	data, err := json.MarshalIndent(headers, "", "  ")
	if err != nil || string(data) == "null" {
		return nil
	}
	return wirePart("HTTP 头 · 已脱敏", string(data), false)
}

func liveDocument(ref callRef, call gateway.Call, hidden bool) *callDocument {
	if call.Archive != "" {
		ref.archive = call.Archive
	}
	doc := &callDocument{ref: ref, hidden: hidden}
	if !hidden {
		doc.parts[0] = wirePart("请求正文", call.RequestBody, call.RequestTruncated)
		doc.parts[1] = wirePart("响应正文", call.ResponseBody, call.ResponseTruncated)
	}
	doc.parts[2] = headerPart(call.Headers())
	return doc
}

func (d *Inspector) OpenRequestWire(r stats.Request) {
	if r.Remote {
		d.Tell("请在来源设备上查看请求与响应")
		return
	}
	d.readCall(callRef{route: r.Route, at: r.At}, &r)
}

func (d *Inspector) openCall(ref callRef) { d.readCall(ref, nil) }

func (d *Inspector) readCall(ref callRef, selected *stats.Request) {
	run := d.Running
	d.Host.Prepare("请求与响应", func(ctx context.Context) (*core.Sheet, error) {
		target := ref
		if run != nil && run.Server != nil {
			var call gateway.Call
			var ok bool
			if ref.id > 0 {
				call, ok = run.Server.RecentCall(ref.id)
			} else {
				call, ok = run.Server.RouteCall(ref.route)
			}
			if ok && ref.matches(call) {
				return d.callSheet(liveDocument(ref, call, gateway.HidesRequestText())), nil
			}
		}
		if target.archive == "" && ref.route > 0 {
			if route, ok := gateway.HistoryRoute(ref.route, ref.at.In(gateway.HistoryZone())); ok && route.Time.Equal(ref.at) {
				target.archive = route.Archive
			}
		}
		if target.archive == "" && selected != nil {
			src, err := stats.ResolveRequest(ctx, *selected)
			if err != nil {
				return nil, err
			}
			target.archive = src.Archive
		}
		if target.archive != "" {
			return d.archivePreview(ctx, target)
		}
		return &core.Sheet{Title: "请求与响应", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "这次调用已不在内置网关的近期记录中，且没有找到对应的请求归档。")
			d.privacyButton(c, "请求归档")
		}}, ctx.Err()
	})
}

type previewPart struct {
	gateway.ArchivePart
	Omitted bool
}

type archiveResult struct {
	ID                string
	Request, Response *previewPart
	Bytes             int64
	Large             bool
}

func archiveQuery(name string) (url.Values, error) {
	date, id, _ := strings.Cut(name, "/")
	if _, ok := gateway.ArchiveName(date, id); !ok {
		return nil, errors.New("请求归档标识无效")
	}
	return url.Values{"date": {date}, "id": {id}}, nil
}

func archiveBody(name string, p *previewPart) []pieceBlock {
	if p == nil {
		return nil
	}
	if p.Omitted {
		return []pieceBlock{{title: name, note: "正文过大（" + widgets.ByteLabel(p.Size) + "），请导出完整归档查看。"}}
	}
	return wirePart(name, p.Body, p.Truncated)
}

func (d *Inspector) archivePreview(ctx context.Context, ref callRef) (*core.Sheet, error) {
	q, err := archiveQuery(ref.archive)
	if err != nil {
		return nil, err
	}
	var result archiveResult
	if err := magpieapi.Local.Call(ctx, "archive", q, nil, &result); err != nil {
		return nil, err
	}
	if result.ID != "" && result.ID != ref.archive {
		return nil, errors.New("归档标识与当前请求不一致")
	}
	doc := &callDocument{ref: ref, archive: true}
	if result.Large {
		doc.parts[0] = []pieceBlock{{note: "归档超过预览大小，请导出到文件。"}}
	} else {
		doc.parts[0] = archiveBody("已归档的请求", result.Request)
		doc.parts[1] = archiveBody("已归档的响应", result.Response)
		headers := make(map[string]map[string][]string)
		if result.Request != nil && len(result.Request.Headers) > 0 {
			headers["请求"] = result.Request.Headers
		}
		if result.Response != nil && len(result.Response.Headers) > 0 {
			headers["响应"] = result.Response.Headers
		}
		if len(headers) > 0 {
			doc.parts[2] = headerPart(headers)
		}
	}
	return d.callSheet(doc), nil
}

func (d *Inspector) exportArchive(ref callRef) {
	d.Host.PromptSheet(&core.Sheet{Title: "导出请求归档", Submit: "导出", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "将这次调用已归档的完整请求、响应和 HTTP 头保存为 JSON 文件到下载目录。")
	}, Apply: func(ctx context.Context) (string, error) {
		q, err := archiveQuery(ref.archive)
		if err != nil {
			return "", err
		}
		var result struct{ Path string }
		err = magpieapi.Local.Call(ctx, "archive/export", q, struct{}{}, &result)
		return result.Path, err
	}, Success: func(path string) {
		d.Host.PromptSheet(&core.Sheet{Title: "已导出请求归档", Body: func(c *ui.Context) {
			widgets.Paragraph(c, path)
			widgets.Button(c, "复制文件路径", false, func() { d.CopyText(path) })
		}})
	}})
}

func (d *Inspector) callSheet(doc *callDocument) *core.Sheet {
	ref := doc.ref
	labels := []string{"请求", "响应", "HTTP 头"}
	selected := 0
	if doc.hidden && len(doc.parts[2]) > 0 {
		selected = 2
	}
	var limits [3]int
	title := "请求与响应"
	if doc.archive {
		title = "请求归档"
	}
	title += "  ·  " + ref.at.In(widgets.DisplayZone()).Format("01/02 15:04:05")
	return &core.Sheet{Title: title, Width: 860, Dismiss: func() { doc.parts = [3][]pieceBlock{} }, FullBody: func(c *ui.Context) {
		widgets.Row(c, 48).Gap(7).Children(func() {
			for i, name := range labels {
				widgets.TabButton(c, name, i == selected, func() { selected = i })
			}
			ui.Spacer(c)
			if ref.id > 0 {
				widgets.Button(c, "最近调用", false, d.OpenRecentCalls)
			}
			if ref.archive != "" {
				if !doc.archive {
					widgets.Button(c, "预览归档", false, func() {
						d.Host.Prepare("请求归档", func(ctx context.Context) (*core.Sheet, error) { return d.archivePreview(ctx, ref) })
					})
				}
				widgets.Button(c, "导出归档", false, func() { d.exportArchive(ref) })
			}
		})
		widgets.Rule(c)
		widgets.ScrollPage(c, "wire-"+labels[selected], func() {
			if doc.hidden && selected < 2 {
				widgets.Paragraph(c, magpieapi.HiddenRequestIssue)
				d.privacyButton(c, "请求正文")
				return
			}
			if selected == 2 && len(doc.parts[selected]) == 0 {
				widgets.Empty(c, "这次调用没有保留 HTTP 头")
				return
			}
			d.showBlocks(c, doc.parts[selected], &limits[selected])
		})
	}}
}
