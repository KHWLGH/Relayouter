package history

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func emptyCandidate(row sessions.Managed, now time.Time) bool {
	if row.Agent == "" || row.Agent == "opencode" || row.Pending || !row.Deletable || row.Permanent || row.Forget || row.Undeletable != "" ||
		row.ReadOnly || row.Gateway || !row.Transcript || row.Files != 1 || row.Path == "" || row.ID == "" {
		return false
	}
	if row.Messages != 0 || row.Title != "" || row.Nickname != "" || row.Tokens != (sessions.Tokens{}) ||
		row.Cost != 0 || row.Unpriced != 0 || !idleSince(row.Last, now) {
		return false
	}
	return row.Role != "subagent" && row.Role != "branch" && row.ParentSession == "" && row.BranchOf == "" && row.ForkOf == "" &&
		(row.RootSession == "" || row.RootSession == row.ID) &&
		row.Whole == nil && len(row.Subagents)+len(row.Copies)+len(row.Subs) == 0
}

// A parser can skip a malformed or unfamiliar line. Only accept blank
// files and known bookkeeping records, even if the transcript looks empty.
func metadataOnly(s sessions.Session) bool {
	f, err := os.Open(s.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) != 0 && !emptyRecord(s.Agent, s.ID, line) {
			return false
		}
	}
	return lines.Err() == nil
}

func emptyRecord(agent, id string, line []byte) bool {
	var record struct {
		Type, ID string
		Message  json.RawMessage
		Payload  struct{ Type, ID string }
		Snapshot struct{ TrackedFileBackups map[string]json.RawMessage }
	}
	if json.Unmarshal(line, &record) != nil || len(record.Message) != 0 {
		return false
	}
	switch agent {
	case "codex":
		if record.Type == "session_meta" {
			return record.Payload.ID == id
		}
		switch record.Payload.Type {
		case "thread_settings_applied", "task_started", "turn_aborted":
			return record.Type == "event_msg"
		}
	case "claude":
		return record.Type == "file-history-snapshot" && len(record.Snapshot.TrackedFileBackups) == 0
	case "pi", "omp", "raft", "cindy":
		return record.Type == "session" && record.ID == id
	}
	return false
}

func emptyFile(row sessions.Managed, now time.Time) os.FileInfo {
	info, err := os.Lstat(row.Path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != row.Size || !idleSince(info.ModTime(), now) {
		return nil
	}
	if !metadataOnly(row.Session) {
		return nil
	}
	tr, err := sessions.TranscriptOf(row.Session)
	if err != nil || tr.Cut || tr.Tail || tr.From != 0 || tr.Turns != 0 || len(tr.Parts) != 0 {
		return nil
	}
	return info
}

type emptyReview struct {
	server *gateway.Server
	files  map[sessionRef]os.FileInfo
}

// Recheck after confirmation as well. Any change to the reviewed set
// invalidates the operation before the first trash request.
func (r *emptyReview) check(ctx context.Context, rows []sessions.Managed) ([]sessions.Managed, error) {
	marked, err := labels.Read()
	if err != nil {
		return nil, err
	}
	used := make(map[sessionRef]bool)
	for _, g := range usage.GatewayLasts() {
		used[sessionRef{g.Agent, g.ID}] = true
	}
	if r.server != nil {
		for _, reading := range r.server.Speeds() {
			if reading.Live {
				used[sessionRef{reading.Agent, reading.Session}] = true
			}
		}
	}
	now := time.Now()
	files := make(map[sessionRef]os.FileInfo)
	var checked []sessions.Managed
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !emptyCandidate(row, now) {
			continue
		}
		var protected bool
		sessions.EachGatewayKey(&row.Session, func(agent, id string) bool {
			protected = used[sessionRef{agent, id}] || len(marked.Of(agent, id)) > 0
			return !protected
		})
		if protected {
			continue
		}
		info := emptyFile(row, now)
		if info == nil {
			continue
		}
		key := sessionRef{row.Agent, row.ID}
		if files[key] != nil {
			return nil, errors.New("发现重复的会话标识，请刷新后重新检查")
		}
		if r.files != nil {
			old := r.files[key]
			if old == nil || !os.SameFile(old, info) || old.Size() != info.Size() || !old.ModTime().Equal(info.ModTime()) {
				continue
			}
		}
		files[key] = info
		checked = append(checked, row)
	}
	if r.files != nil && (len(checked) != len(rows) || len(files) != len(r.files)) {
		return nil, errors.New("空会话的文件、内容或活动状态已变化，请刷新后重新检查")
	}
	if r.files == nil {
		r.files = files
	}
	return checked, ctx.Err()
}

func (d *Browser) planEmptyCleanup(candidates []sessions.Session) {
	var server *gateway.Server
	if d.Running != nil {
		server = d.Running.Server
	}
	d.Host.Prepare("清理空会话", func(ctx context.Context) (*core.Sheet, error) {
		rows, err := ManagedSelection(ctx, candidates)
		if err != nil {
			return nil, err
		}
		review := &emptyReview{server: server}
		checked, err := review.check(ctx, rows)
		if err != nil {
			return nil, err
		}
		if len(checked) == 0 {
			return &core.Sheet{Title: "清理空会话", Body: func(c *ui.Context) {
				widgets.Paragraph(c, "当前筛选范围内没有可安全移入回收站的空会话。")
			}}, nil
		}
		return d.deleteSheet(checked, review, smallSelection{}), nil
	})
}
