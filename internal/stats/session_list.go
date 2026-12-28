package stats

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const InputPageSize = 24

// Keep the long tail out of the startup snapshots. Open these two views
// only when the user inspects sessions or an individual context window.
type SessionList struct {
	Rows []Session
}

type InputPage struct {
	ID      string
	Offset  int
	Prompts []Prompt
	More    bool
}

func (x *Index) sessionRead(ctx context.Context, p *Page) (*sql.Tx, error) {
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	tx, err := x.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	var generation int64
	if err := tx.QueryRowContext(ctx, "SELECT generation FROM revision WHERE id=1").Scan(&generation); err != nil {
		tx.Rollback()
		return nil, err
	}
	if generation != p.Revision {
		tx.Rollback()
		return nil, errors.New("用量已更新，请刷新会话")
	}
	return tx, nil
}

func (x *Index) ActiveSessions(ctx context.Context, p *Page) (*SessionList, error) {
	tx, err := x.sessionRead(ctx, p)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	where, args := (Query{}).condition(p)
	// The search column is case-folded. Read the original spelling once per
	// session and resolve timestamp ties as the request list does.
	rows, err := tx.QueryContext(ctx, `WITH active AS (
			SELECT session, count(*) FILTER(WHERE outcome!='attempt') AS calls,
				sum(tokens) AS tokens,total(usd) AS usd,max(ts) AS latest
			FROM facts`+where+` AND session!='' AND tokens IS NOT NULL GROUP BY session
		)
		SELECT a.session,f.agent,json_extract(CAST(f.detail AS TEXT),'$.Model'),
			a.calls,a.tokens,a.usd,a.latest
		FROM active a JOIN facts f ON f.id = (
			SELECT id FROM facts WHERE session=a.session AND ts=a.latest AND tokens IS NOT NULL
			ORDER BY id LIMIT 1
		) ORDER BY a.latest DESC,f.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &SessionList{Rows: make([]Session, 0, p.Active)}
	for rows.Next() {
		var item Session
		var latest int64
		if err := rows.Scan(&item.ID, &item.Agent, &item.Model, &item.Calls, &item.Tokens, &item.Cost, &latest); err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	return out, nil
}

func (x *Index) SessionInputs(ctx context.Context, p *Page, session string, offset int) (*InputPage, error) {
	if session == "" || offset < 0 {
		return nil, errors.New("会话参数无效")
	}
	tx, err := x.sessionRead(ctx, p)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	where, args := (Query{Session: session}).condition(p)
	rows, err := tx.QueryContext(ctx, "SELECT detail FROM facts"+where+" AND has_input=1 ORDER BY ts DESC,id LIMIT ? OFFSET ?", append(args, InputPageSize+1, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &InputPage{ID: session, Offset: offset}
	for rows.Next() {
		if len(out.Prompts) == InputPageSize {
			out.More = true
			break
		}
		var data []byte
		var r Request
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		out.Prompts = append(out.Prompts, Prompt{At: r.At, Model: r.Model, Input: r.Input, Read: r.Read, Write: r.Write})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	return out, nil
}
