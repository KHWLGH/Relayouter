package stats

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// SaveCSV streams every matching row, in list order, from one revision.
// The temporary file is private until the cursor and permission checks pass.
func (x *Index) SaveCSV(ctx context.Context, q Query, path string) (int, error) {
	return x.saveCSV(ctx, q, path, false)
}

// SaveMCPCSV exports one row per server/tool pair under the request filters.
func (x *Index) SaveMCPCSV(ctx context.Context, q Query, path string) (int, error) {
	if !q.PicksMCP() {
		return 0, errors.New("请先选择 MCP 工具")
	}
	return x.saveCSV(ctx, q, path, true)
}

func (x *Index) saveCSV(ctx context.Context, q Query, path string, tools bool) (int, error) {
	if q.Label != "" && q.labelMembers == "" {
		if err := q.resolveLabel(); err != nil {
			return 0, err
		}
	}
	zone := settings.Location()
	tx, err := x.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var generation int64
	if err := tx.QueryRowContext(ctx, "SELECT generation FROM revision WHERE id=1").Scan(&generation); err != nil {
		return 0, err
	}
	p, err := x.summary(ctx, tx, generation, q.Period)
	if err != nil {
		return 0, err
	}
	where, args := q.condition(p)
	file, err := os.CreateTemp(filepath.Dir(path), ".relayouter-*.tmp")
	if err != nil {
		return 0, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	buf := bufio.NewWriterSize(file, 64<<10)
	if _, err = buf.WriteString("\uFEFF"); err != nil {
		return 0, err
	}
	w := csv.NewWriter(buf)
	w.UseCRLF = true
	var count int
	if tools {
		selected := Page{Query: q, From: p.From, Until: p.Until}
		if err = selected.readMCPTools(ctx, tx, where, args); err != nil {
			return 0, err
		}
		count, err = writeMCPTools(ctx, w, zone, selected.Tools)
	} else {
		var rs *sql.Rows
		rs, err = tx.QueryContext(ctx, "SELECT detail FROM facts"+where+" ORDER BY ts DESC,id", args...)
		if err != nil {
			return 0, err
		}
		defer rs.Close()
		count, err = writeRequests(w, zone, rs)
	}
	if err != nil {
		return 0, err
	}
	w.Flush()
	if err = w.Error(); err != nil {
		return 0, err
	}
	if err = buf.Flush(); err != nil {
		return 0, err
	}
	if err = file.Close(); err != nil {
		return 0, err
	}
	if err = ctx.Err(); err != nil {
		return 0, err
	}
	if !p.Current() {
		return 0, errors.New("统计范围已变更，请重新导出")
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return 0, err
	}
	return count, nil
}

func writeMCPTools(ctx context.Context, w *csv.Writer, zone *time.Location, tools []usage.ToolCalls) (int, error) {
	if err := w.Write([]string{"MCP 服务器", "MCP 工具", "调用次数", "日均调用", "失败次数", "最近调用"}); err != nil {
		return 0, err
	}
	for _, t := range tools {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err := w.Write([]string{csvText(t.Server), csvText(t.Tool), strconv.Itoa(t.Calls),
			strconv.FormatFloat(t.PerDay, 'f', 4, 64), strconv.Itoa(t.Failed), t.Last.In(zone).Format(time.RFC3339Nano)}); err != nil {
			return 0, err
		}
	}
	return len(tools), nil
}

func writeRequests(w *csv.Writer, zone *time.Location, rs *sql.Rows) (int, error) {
	err := w.Write([]string{"时间", "来源", "Agent", "模型", "供应商", "用途", "状态", "HTTP", "输入", "输出", "推理", "缓存读取", "缓存写入", "首字毫秒", "总耗时毫秒", "估算费用 USD", "MCP 服务器", "MCP 工具", "实测输出速度 Token/s", "估算输出速度下限 Token/s"})
	if err != nil {
		return 0, err
	}
	count := 0
	for rs.Next() {
		var data []byte
		if err = rs.Scan(&data); err != nil {
			return 0, err
		}
		var r Request
		if err = json.Unmarshal(data, &r); err != nil {
			return 0, err
		}
		cost := ""
		if r.Priced {
			cost = strconv.FormatFloat(r.Cost, 'f', 8, 64)
		}
		var server, tool string
		if r.Source == usage.SourceMCP {
			server, tool = csvText(r.MCPServer), csvText(r.Requested)
		}
		var speed, floor string
		if r.TPS > 0 {
			speed = strconv.FormatFloat(r.TPS, 'f', -1, 64)
		} else if r.FloorTPS > 0 {
			floor = strconv.FormatFloat(r.FloorTPS, 'f', -1, 64)
		}
		if err = w.Write([]string{r.At.In(zone).Format(time.RFC3339Nano), csvText(r.Source), csvText(r.Agent), csvText(r.Model), csvText(r.Provider), csvText(r.Kind), r.Status,
			strconv.Itoa(r.Code), strconv.Itoa(r.Input), strconv.Itoa(r.Output), strconv.Itoa(r.Reasoning), strconv.Itoa(r.Read), strconv.Itoa(r.Write),
			strconv.FormatInt(r.TTFT, 10), strconv.FormatInt(r.Duration, 10), cost, server, tool, speed, floor}); err != nil {
			return 0, err
		}
		count++
	}
	return count, rs.Err()
}

// An upstream model name can be a spreadsheet formula. Also guard a
// second cell opened by a regional delimiter, as Magpie's WriteSheet does.
func csvText(s string) string {
	var out strings.Builder
	first := true
	for _, r := range s {
		if first && strings.ContainsRune("=+-@", r) {
			out.WriteByte('\'')
		}
		out.WriteRune(r)
		first = strings.ContainsRune(";\t\r\n", r) || first && (unicode.IsSpace(r) || unicode.IsControl(r) || r == '"' || r == '\ufeff')
	}
	return out.String()
}
