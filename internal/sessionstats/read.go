package sessionstats

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"golang.org/x/sync/errgroup"
)

func ReadActivityList(ctx context.Context, prev *ActivityList) (*ActivityList, error) {
	had := ""
	if prev != nil {
		had = prev.tag
	}
	response, err := magpieapi.Local.Get(ctx, "sessions", url.Values{"effort": {"0"}}, had)
	if err != nil {
		return nil, err
	}
	if response.Same {
		return prev, nil
	}
	next := &ActivityList{tag: response.Tag}
	if response.Delta != "" {
		if had == "" {
			return nil, errors.New("会话增量缺少上一份列表")
		}
		if response.Delta == "sessions" && next.applyDelta(response.Body, prev) == nil {
			return next, nil
		}
		// A different row encoding or a stale run cannot be applied to
		// this snapshot. Retry once without advertising the previous tag.
		return ReadActivityList(ctx, nil)
	}
	if err := json.Unmarshal(response.Body, next); err != nil {
		return nil, err
	}
	if next.Sessions == nil {
		return nil, errors.New("未收到完整会话列表")
	}
	for i := range next.Sessions {
		if next.Sessions[i].Agent == "" || next.Sessions[i].ID == "" {
			return nil, errors.New("会话列表缺少会话标识")
		}
	}
	next.byHash = next.hashIndex()
	return next, nil
}

// A run [from, count] indexes the previous listing. An object is a
// changed or new row. Never overwrite a list a visible view still uses.
func (l *ActivityList) applyDelta(data []byte, prev *ActivityList) error {
	var delta struct {
		Sessions []json.RawMessage
		Labels   []labels.Count
	}
	if err := json.Unmarshal(data, &delta); err != nil {
		return err
	}
	if delta.Sessions == nil {
		return errors.New("会话增量缺少列表")
	}
	rows := make([]LocalConversation, 0, len(prev.Sessions))
	for _, part := range delta.Sessions {
		if len(part) > 0 && part[0] == '[' {
			var run []int
			if json.Unmarshal(part, &run) != nil || len(run) != 2 || run[0] < 0 || run[1] < 1 || run[0] > len(prev.Sessions)-run[1] {
				return errors.New("会话增量范围无效")
			}
			rows = append(rows, prev.Sessions[run[0]:run[0]+run[1]]...)
			continue
		}
		var s LocalConversation
		if err := json.Unmarshal(part, &s); err != nil {
			return err
		}
		if s.Agent == "" || s.ID == "" {
			return errors.New("会话增量缺少会话标识")
		}
		rows = append(rows, s)
	}
	l.Sessions, l.Labels = rows, delta.Labels
	l.byHash = l.hashIndex()
	return nil
}

func readActivitySpan(ctx context.Context, q url.Values, prev *ActivityRange) (*ActivityRange, error) {
	had := ""
	if prev != nil {
		had = prev.tag
	}
	response, err := magpieapi.Local.Get(ctx, "sessions/stats", q, had)
	if err != nil {
		return nil, err
	}
	if response.Same {
		return prev, nil
	}
	next := &ActivityRange{tag: response.Tag}
	return next, json.Unmarshal(response.Body, next)
}

// A period or label changes the stats, but not the all-time listing.
// The remaining filters only need a new overview.
func ReadActivity(ctx context.Context, f ActivityFilter, prev *SessionActivity, refresh bool) (*SessionActivity, error) {
	x := &SessionActivity{Filter: f}
	q := url.Values{"days": {strconv.Itoa(f.Days)}, "effort": {"0"}}
	if f.Label != "" {
		q.Set("label", f.Label)
	}
	if prev != nil {
		x.List = prev.List
		if f.Days == prev.Filter.Days && f.Label == prev.Filter.Label {
			x.Span = prev.Span
		}
	}
	// Only a project selection needs the range's folder-to-repo mapping.
	// All three initial reads can share Magpie's session index concurrently.
	readOverview := func(ctx context.Context) error {
		params := url.Values{"days": q["days"], "effort": q["effort"], "agent": {f.Agent}, "model": {f.Model}}
		if f.Label != "" {
			params.Set("label", f.Label)
		}
		if f.Place != "" {
			key := "cwd"
			x.Filter.Place = x.Span.place(f.Place)
			for _, repo := range x.Span.Repos {
				if strings.EqualFold(repo, x.Filter.Place) {
					key, x.Filter.Place = "repo", repo
					break
				}
			}
			params.Set(key, x.Filter.Place)
		}
		return magpieapi.Local.Call(ctx, "sessions/overview", params, nil, &x.Overview)
	}
	group, readCtx := errgroup.WithContext(ctx)
	if x.List == nil || refresh {
		group.Go(func() error {
			var err error
			x.List, err = ReadActivityList(readCtx, x.List)
			return err
		})
	}
	if x.Span == nil || refresh {
		group.Go(func() error {
			var err error
			x.Span, err = readActivitySpan(readCtx, q, x.Span)
			return err
		})
	}
	if f.Place == "" {
		group.Go(func() error { return readOverview(readCtx) })
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if f.Place != "" {
		if err := readOverview(ctx); err != nil {
			return nil, err
		}
	}
	if prev != nil && x.Filter == prev.Filter && x.List == prev.List && x.Span == prev.Span && reflect.DeepEqual(x.Overview, prev.Overview) {
		return prev, ctx.Err()
	}
	x.Summarize()
	return x, ctx.Err()
}
