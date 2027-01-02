package stats

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// A day's projection has no request bodies, account names or key values.
// Keeping each hour separately makes a 24-hour view as cheap as a month.
// The two incomplete hours still use the exact per-request timestamps.
type groupKey struct {
	Source, Model, Provider, Agent, Account, Caller, Purpose string
	Answer                                                   string `json:",omitempty"`
}

func groupOf(r *Request) groupKey {
	return groupKey{
		Answer: strings.ToLower(usage.Picked(r.Model, r.Served)),
		Source: r.Source, Model: strings.ToLower(r.Model), Provider: r.Provider, Agent: r.Agent,
		Account: r.Account, Caller: r.Caller, Purpose: usage.PurposeOf(r.Kind),
	}
}

type hourSum struct {
	Group groupKey
	Last  int64
	Rows  int
	Sum   aggregate
}

// Requests are newest first. Bins retain this order and their latest
// timestamp, so the same idle-client rule works for every date range.
func encodeHours(rows []Request, zone *time.Location) ([]byte, error) {
	var bins []hourSum
	index := map[groupKey]int{}
	var hour time.Time
	for i := range rows {
		r := &rows[i]
		if hour.IsZero() || r.At.Before(hour) {
			hour = wallHour(r.At.In(zone))
			clear(index)
		}
		k := groupOf(r)
		j, found := index[k]
		if !found {
			j = len(bins)
			index[k] = j
			bins = append(bins, hourSum{Group: k, Last: r.At.UnixNano()})
		}
		b := &bins[j]
		b.Rows++
		b.Sum.add(r)
	}
	return marshalHours(bins)
}

func readHours(ctx context.Context, tx *sql.Tx, all, gw *report) error {
	loc := all.now.Location()
	start := time.Unix(0, all.page.From).In(loc)
	end := time.Unix(0, all.page.Until).In(loc)
	from, until := wallHour(start), wallHour(end)
	if from.Before(start) {
		from = from.Add(time.Hour)
	}
	if !from.Before(until) {
		return readPartial(ctx, tx, all, gw, start, end)
	}
	if err := readPartial(ctx, tx, all, gw, until, end); err != nil {
		return err
	}
	err := visitHours(ctx, tx, from, until, func(bin *hourSum) {
		at := time.Unix(0, bin.Last)
		add := func(a *aggregate) {
			if a.last.IsZero() {
				a.last = at
			}
			a.merge(&bin.Sum)
		}
		all.accumulate(bin.Group, at, bin.Rows, add)
		if through(bin.Group.Source) {
			gw.accumulate(bin.Group, at, bin.Rows, add)
		}
	})
	if err != nil {
		return err
	}
	return readPartial(ctx, tx, all, gw, start, from)
}

func visitHours(ctx context.Context, tx *sql.Tx, from, until time.Time, visit func(*hourSum)) error {
	rows, err := tx.QueryContext(ctx, "SELECT sums FROM daily WHERE day>=? AND day<=? ORDER BY day DESC",
		from.Format(time.DateOnly), until.Add(-time.Nanosecond).Format(time.DateOnly))
	if err != nil {
		return err
	}
	defer rows.Close()
	start, end := from.UnixNano(), until.UnixNano()
	inRange := func(bin *hourSum) {
		if bin.Last >= start && bin.Last < end {
			visit(bin)
		}
	}
	for rows.Next() {
		var raw sql.RawBytes
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := decodeHours(raw, inRange); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readPartial(ctx context.Context, tx *sql.Tx, all, gw *report, from, until time.Time) error {
	if !from.Before(until) {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT detail FROM facts WHERE ts>=? AND ts<? ORDER BY ts DESC,id", from.UnixNano(), until.UnixNano())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var r Request
		if err := rows.Scan(&data); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		k := groupOf(&r)
		add := func(a *aggregate) { a.add(&r) }
		all.accumulate(k, r.At, 1, add)
		if through(r.Source) {
			gw.accumulate(k, r.At, 1, add)
		}
	}
	return rows.Err()
}

// Fold overlapping groups in the boundary hour. A hot hour must not
// accumulate one extra bin per refresh.
func extendHours(newest, old []byte, zone *time.Location) ([]byte, error) {
	var bins []hourSum
	index := map[groupKey]int{}
	var hour time.Time
	merge := func(h *hourSum) {
		at := time.Unix(0, h.Last).In(zone)
		if hour.IsZero() || at.Before(hour) {
			hour = wallHour(at)
			clear(index)
		}
		if i, ok := index[h.Group]; ok {
			bins[i].Rows += h.Rows
			bins[i].Sum.merge(&h.Sum)
		} else {
			index[h.Group] = len(bins)
			bins = append(bins, *h)
		}
	}
	if err := decodeHours(newest, merge); err != nil {
		return nil, err
	}
	if err := decodeHours(old, merge); err != nil {
		return nil, err
	}
	return marshalHours(bins)
}
