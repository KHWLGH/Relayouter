package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const memoryKind = "记忆"

var memoryKinds = []widgets.NamedValue{
	{Value: memory.Profile, Name: "个人信息"}, {Value: memory.Preference, Name: "偏好"},
	{Value: memory.Rule, Name: "规则"}, {Value: memory.Reference, Name: "参考"},
	{Value: memory.Fact, Name: "事实"}, {Value: memory.Procedure, Name: "流程"},
	{Value: memory.Episode, Name: "决策"},
}

var memoryStates = []widgets.NamedValue{
	{Value: memory.Active, Name: "使用中"}, {Value: memory.Candidate, Name: "待审核"}, {Value: memory.Archived, Name: "已归档"},
}

type memoryRow struct {
	item  *memory.Memory
	words string
}

type memoryBook struct {
	dir          string
	scopes       []widgets.NamedValue
	names        map[string]string
	roots        map[string]string
	projects     map[string]*memory.Project
	rows         map[string][]memoryRow
	counts       map[string]int
	digestAgents []string
	digestOff    bool
	omitWhy      bool
}

func memoryTab(status string) string {
	switch status {
	case memory.Archived, memory.Superseded:
		return memory.Archived
	case memory.Candidate:
		return memory.Candidate
	default:
		return memory.Active
	}
}

// Read only on opening Memory. Magpie's reader handles both the old store
// and its Markdown migration. A UI search must not count as an Agent recall.
func (lib *ResourceLibrary) readMemories(ctx context.Context) (*memoryBook, error) {
	dir := memory.Dir()
	items, projects, err := memory.All()
	if err != nil {
		return nil, err
	}
	on, agents, err := library.MemoryInInstructions()
	if err != nil {
		return nil, err
	}
	omitWhy, err := memory.DigestOmitWhy()
	if err != nil {
		return nil, err
	}
	b := &memoryBook{
		dir: dir, names: map[string]string{memory.Global: "全局"}, roots: map[string]string{},
		projects: make(map[string]*memory.Project),
		rows:     map[string][]memoryRow{}, counts: map[string]int{},
		digestAgents: agents, digestOff: !on, omitWhy: omitWhy,
	}
	for key, p := range projects {
		if p == nil {
			continue
		}
		scope := "project:" + key
		b.projects[scope] = p
		b.names[scope] = "项目  " + widgets.Fallback(p.Name, key)
		for _, root := range p.Roots {
			b.roots[strings.ToLower(filepath.Clean(root))] = scope
		}
	}
	// A newly registered project can have no memories yet. Resolve its
	// repository identity outside the UI loop, including nested folders.
	for _, project := range lib.projects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir := project.Dir
		if !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 {
			continue
		}
		key := strings.ToLower(filepath.Clean(dir))
		if b.roots[key] != "" {
			continue
		}
		p := memory.ProjectOf(dir)
		scope := memory.ScopeOf(p)
		if scope == "" {
			continue
		}
		b.roots[key] = scope
		b.projects[scope] = p
		if b.names[scope] == "" {
			b.names[scope] = "项目  " + widgets.Fallback(p.Name, p.Key)
		}
	}
	for _, a := range lib.Agents {
		id, _, _ := strings.Cut(a.ID, "@")
		b.names["agent:"+id] = "Agent  " + a.Name
	}
	// All is newest first. Within each tab, put pinned entries first.
	slices.SortStableFunc(items, func(a, b *memory.Memory) int {
		if a.Pinned == b.Pinned {
			return 0
		}
		if a.Pinned {
			return -1
		}
		return 1
	})
	for _, m := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if b.names[m.Scope] == "" {
			if id, ok := strings.CutPrefix(m.Scope, "agent:"); ok {
				b.names[m.Scope] = "Agent  " + id
			} else {
				b.names[m.Scope] = strings.TrimPrefix(m.Scope, "project:")
			}
		}
		kind := widgets.NameOf(memoryKinds, m.Kind)
		words := strings.Join([]string{m.Text, m.Why, kind, m.Kind, m.Scope, b.names[m.Scope], "#" + strings.Join(m.Tags, " #")}, " ")
		tab := memoryTab(m.Status)
		b.rows[tab] = append(b.rows[tab], memoryRow{item: m, words: strings.ToLower(words)})
		b.counts[m.Scope]++
		b.counts[""]++
	}
	for scope, name := range b.names {
		if scope != memory.Global {
			b.scopes = append(b.scopes, widgets.NamedValue{Value: scope, Name: name})
		}
	}
	slices.SortFunc(b.scopes, func(a, b widgets.NamedValue) int {
		if a.Name == b.Name {
			return strings.Compare(a.Value, b.Value)
		}
		return strings.Compare(a.Name, b.Name)
	})
	b.scopes = slices.Insert(b.scopes, 0, widgets.NamedValue{Value: memory.Global, Name: b.names[memory.Global]})
	if dir != memory.Dir() {
		return nil, core.ErrChanged
	}
	return b, ctx.Err()
}

func (d *Library) selectedMemoryScope(b *memoryBook) string {
	if d.AgentFilter != "" {
		// Magpie shares an Agent's memories across its local and WSL targets.
		id, _, _ := strings.Cut(d.AgentFilter, "@")
		return "agent:" + id
	}
	if d.projectFilter != "" {
		if scope := b.roots[strings.ToLower(filepath.Clean(d.projectFilter))]; scope != "" {
			return scope
		}
		return "project:dir:" + filepath.ToSlash(filepath.Clean(d.projectFilter))
	}
	return d.memoryScope
}

func (b *memoryBook) filter(status, scope, query string) []memoryRow {
	rows := b.rows[memoryTab(status)]
	words := strings.Fields(strings.ToLower(query))
	if scope == "" && len(words) == 0 {
		return rows
	}
	var out []memoryRow
	for _, row := range rows {
		if scope != "" && row.item.Scope != scope {
			continue
		}
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(row.words, w) }) {
			out = append(out, row)
		}
	}
	return out
}

type memoryDraft struct {
	text, why, tags, kind, scope string
}

func (v memoryDraft) input() (memory.Input, error) {
	v.text = strings.TrimSpace(v.text)
	v.why = strings.TrimSpace(v.why)
	if v.text == "" || utf8.RuneCountInString(v.text) > memory.MaxText {
		return memory.Input{}, fmt.Errorf("请输入 1 到 %d 个字符的记忆内容", memory.MaxText)
	}
	tags := memory.CleanTags(strings.FieldsFunc(v.tags, func(r rune) bool { return r == ',' || r == '，' }))
	return memory.Input{Text: &v.text, Why: &v.why, Kind: &v.kind, Scope: &v.scope, Tags: &tags}, nil
}

// Serialize the local read-check-write and publication. A recall may
// legitimately have updated Used/Uses without changing the user's draft.
var memoryMu sync.Mutex

func (b *memoryBook) change(ctx context.Context, before *memory.Memory, write func() (string, error)) (string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if memory.Dir() != b.dir {
		return "", core.ErrChanged
	}
	if before != nil {
		cur, err := memory.Get(before.ID)
		if errors.Is(err, memory.ErrNotFound) {
			return "", core.ErrChanged
		}
		if err != nil {
			return "", err
		}
		if !cur.Updated.Equal(before.Updated) || cur.Text != before.Text || cur.Kind != before.Kind ||
			cur.Why != before.Why || cur.Scope != before.Scope || cur.Status != before.Status ||
			cur.Pinned != before.Pinned || cur.Skill != before.Skill || !slices.Equal(cur.Tags, before.Tags) {
			return "", core.ErrChanged
		}
	}
	message, err := write()
	if err != nil {
		return "", err
	}
	// As in Magpie's memoryChanged, the user's change has already committed
	// even if publishing the digest to instructions fails.
	res, err := library.PublishMemory(false)
	if err != nil {
		return message + "，摘要发布失败，请刷新后重试发布", nil
	}
	if res != nil && len(res.Problems) > 0 {
		return i18n.F("%s，%d 项指令同步受阻，请检查「同步分配」", i18n.T(message), len(res.Problems)), nil
	}
	return message, nil
}

func (b *memoryBook) save(ctx context.Context, m *memory.Memory, draft memoryDraft) (string, error) {
	in, err := draft.input()
	if err != nil {
		return "", err
	}
	return b.change(ctx, m, func() (string, error) {
		if m != nil {
			_, err := memory.Edit(m.ID, in, true)
			return "已保存记忆", err
		}
		_, added, err := memory.Save(in, memory.FromUser, nil, b.projects[draft.scope])
		if !added {
			return "已合并到同一范围的已有记忆", err
		}
		return "已记住", err
	})
}
