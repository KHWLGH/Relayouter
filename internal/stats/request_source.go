package stats

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// A source reference lives only for the duration of an explicit detail
// request. Neither the session ID nor the archive name enters a Page.
type RequestSource struct {
	Session, Archive string
	Log              bool
}

func ResolveRequest(ctx context.Context, r Request) (RequestSource, error) {
	if err := ctx.Err(); err != nil {
		return RequestSource{}, err
	}
	if r.Remote {
		return RequestSource{}, errors.New("请在产生请求的设备上查看原始内容")
	}
	zone := usage.Zone("")
	day := r.At.In(zone).Format(time.DateOnly)
	period, ok := usage.RangeOf(day, day)
	if !ok || r.At.IsZero() {
		return RequestSource{}, errors.New("请求时间无效")
	}
	ledger := readPeriod(period, time.Now().In(zone))
	return matchRequest(ctx, r, ledger.Rows)
}

func matchRequest(ctx context.Context, r Request, rows []usage.Row) (RequestSource, error) {
	var source RequestSource
	found := false
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return RequestSource{}, err
		}
		row := &rows[i]
		if row.Computer != "" || !row.Time.Equal(r.At) || row.RouteID != r.Route || row.Agent != r.Agent || row.Provider != r.Provider {
			continue
		}
		session := row.NativeSession
		if session == "" {
			session = row.Session
		}
		if SessionID(row.Agent, session) != r.Session || row.Input != r.Input || row.Output != r.Output || row.Millis != r.Duration {
			continue
		}
		candidate := RequestSource{Session: session, Archive: row.Archive, Log: row.Source == "log"}
		if found && source != candidate {
			return RequestSource{}, errors.New("有多条请求与当前记录相符，请从请求路由查看")
		}
		source, found = candidate, true
	}
	if !found {
		return RequestSource{}, errors.New("原始请求已移动或清理，请刷新账本并检查会话读取权限")
	}
	return source, nil
}
