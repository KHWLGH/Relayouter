package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/labels"
	"golang.org/x/sync/errgroup"
)

func readActivityList(ctx context.Context, prev *activityList) (*activityList, error) {
	had := ""
	if prev != nil {
		had = prev.tag
	}
	w, err := usageResponse(ctx, "sessions", url.Values{"effort": {"0"}}, nil, had)
	if err != nil {
		return nil, err
	}
	if had != "" && w.Header().Get("X-Magpie-Same") == "1" {
		return prev, nil
	}
	next := &activityList{tag: w.Header().Get("X-Magpie-Tag")}
	if w.Header().Get("X-Magpie-Delta") == "sessions" {
		if prev == nil {
			return nil, errors.New("会话增量缺少上一份列表")
		}
		err = next.applyDelta(w.Body.Bytes(), prev)
	} else {
		err = json.Unmarshal(w.Body.Bytes(), next)
	}
	return next, err
}

// A run [from, count] indexes the previous listing. An object is a
// changed or new row. Never overwrite a list a visible view still uses.
func (l *activityList) applyDelta(data []byte, prev *activityList) error {
	var delta struct {
		Sessions []json.RawMessage
		Labels   []labels.Count
	}
	if err := json.Unmarshal(data, &delta); err != nil {
		return err
	}
	rows := make([]localConversation, 0, len(prev.Sessions))
	for _, part := range delta.Sessions {
		if len(part) > 0 && part[0] == '[' {
			var run []int
			if json.Unmarshal(part, &run) != nil || len(run) != 2 || run[0] < 0 || run[1] < 1 || run[0] > len(prev.Sessions)-run[1] {
				return errors.New("会话增量范围无效")
			}
			rows = append(rows, prev.Sessions[run[0]:run[0]+run[1]]...)
			continue
		}
		var s localConversation
		if err := json.Unmarshal(part, &s); err != nil {
			return err
		}
		rows = append(rows, s)
	}
	l.Sessions, l.Labels = rows, delta.Labels
	return nil
}

func readActivitySpan(ctx context.Context, q url.Values, prev *activityRange) (*activityRange, error) {
	had := ""
	if prev != nil {
		had = prev.tag
	}
	w, err := usageResponse(ctx, "sessions/stats", q, nil, had)
	if err != nil {
		return nil, err
	}
	if had != "" && w.Header().Get("X-Magpie-Same") == "1" {
		return prev, nil
	}
	next := &activityRange{tag: w.Header().Get("X-Magpie-Tag")}
	return next, json.Unmarshal(w.Body.Bytes(), next)
}

const activityInterval = 15 * time.Second

func (d *desktop) loadActivity(force bool) {
	d.activityFilter.days = d.sessionDays()
	f, prev := d.activityFilter, d.activity.data
	refresh := force || d.activity.stale || prev != nil && time.Since(d.activityChecked) >= activityInterval
	if d.win == nil || d.activity.busy && f == d.activityPending && !force {
		return
	}
	if !refresh && prev != nil && prev.filter == f {
		if d.activity.busy {
			d.activity.stop()
			d.activity.busy = false
		}
		d.activity.issue = ""
		return
	}
	d.activityPending = f
	if refresh || prev == nil {
		d.activityChecked = time.Now()
	}
	loadData(d, &d.activity, true, func(ctx context.Context) (*sessionActivity, error) {
		return readActivity(ctx, f, prev, refresh)
	})
}

// A period or label changes the stats, but not the all-time listing.
// The remaining filters only need a new overview.
func readActivity(ctx context.Context, f activityFilter, prev *sessionActivity, refresh bool) (*sessionActivity, error) {
	x := &sessionActivity{filter: f}
	q := url.Values{"days": {strconv.Itoa(f.days)}, "effort": {"0"}}
	if f.label != "" {
		q.Set("label", f.label)
	}
	if prev != nil {
		x.list = prev.list
		if f.days == prev.filter.days && f.label == prev.filter.label {
			x.span = prev.span
		}
	}
	// Only a project selection needs the range's folder-to-repo mapping.
	// All three initial reads can share Magpie's session index concurrently.
	readOverview := func(ctx context.Context) error {
		params := url.Values{"days": q["days"], "effort": q["effort"], "agent": {f.agent}, "model": {f.model}}
		if f.label != "" {
			params.Set("label", f.label)
		}
		if f.place != "" {
			key := "cwd"
			x.filter.place = x.span.place(f.place)
			for _, repo := range x.span.Repos {
				if strings.EqualFold(repo, x.filter.place) {
					key, x.filter.place = "repo", repo
					break
				}
			}
			params.Set(key, x.filter.place)
		}
		return usageAPI(ctx, "sessions/overview", params, nil, &x.overview)
	}
	group, readCtx := errgroup.WithContext(ctx)
	if x.list == nil || refresh {
		group.Go(func() error {
			var err error
			x.list, err = readActivityList(readCtx, x.list)
			return err
		})
	}
	if x.span == nil || refresh {
		group.Go(func() error {
			var err error
			x.span, err = readActivitySpan(readCtx, q, x.span)
			return err
		})
	}
	if f.place == "" {
		group.Go(func() error { return readOverview(readCtx) })
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if f.place != "" {
		if err := readOverview(ctx); err != nil {
			return nil, err
		}
	}
	if prev != nil && x.filter == prev.filter && x.list == prev.list && x.span == prev.span && reflect.DeepEqual(x.overview, prev.overview) {
		return prev, ctx.Err()
	}
	x.summarize()
	return x, ctx.Err()
}
