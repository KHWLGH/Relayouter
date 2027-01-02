package stats

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// The build overlay exposes the same clear marks and immutable log
// blocks used by LedgerOfAt. Unpacked development builds use the full path.
var (
	clearKey    func() string
	logPosition func() (int64, string)
	gatewayTail func(int64, string, bool, *time.Location) ([]usage.Row, bool)
)

func savePosition(ctx context.Context, tx *sql.Tx, background []byte, off int64, hash string) error {
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO append_state
        SELECT 1,generation,?,?,? FROM revision WHERE id=1`, background, off, hash)
	return err
}

func readTail(off int64, hash string, sessions bool, zone *time.Location) ([]usage.Row, bool) {
	defer filememo.Hold()()
	defer provider.Hold()()
	return gatewayTail(off, hash, sessions, zone)
}

// Only an unchanged scope and an intact, strictly older publication can
// be extended. Any ambiguity abandons the transaction and runs Refresh's
// usual join. Data errors on write must reach the caller.
func (x *Index) appendLog(ctx context.Context, state sourceState, now time.Time, clears [32]byte, stamp []byte, report func(Update)) (bool, error) {
	var off, generation int64
	var hash string
	err := x.db.QueryRowContext(ctx, `SELECT generation,off,hash FROM append_state
        WHERE id=1 AND background=? AND generation=(SELECT generation FROM revision WHERE id=1)`, state.background).Scan(&generation, &off, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rows, ok := readTail(off, hash, len(state.listing.Sources) > 0, now.Location())
	if !ok {
		return false, nil
	}
	off, hash = logPosition()
	if hash == "" {
		return false, nil
	}
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var latest sql.NullInt64
	if err = tx.QueryRowContext(ctx, "SELECT max(ts) FROM facts").Scan(&latest); err != nil {
		return false, err
	}
	start, end := usage.Today.Since(now), usage.Today.Until(now)
	oldest := rows[len(rows)-1].Time
	if oldest.Before(start) || !rows[0].Time.Before(end) || latest.Valid && oldest.UnixNano() <= latest.Int64 {
		return false, nil
	}

	project := newProjector()
	added := make([]Request, len(rows))
	for i := range rows {
		added[i] = project.request(rows[i])
	}
	if report != nil {
		report(Update{Stage: fmt.Sprintf("正在汇总 %d 条用量记录", len(rows))})
	}
	for _, period := range usage.Periods {
		old, err := x.summary(ctx, tx, generation, period)
		if err != nil {
			return false, ctx.Err()
		}
		var data, digest []byte
		err = tx.QueryRowContext(ctx, "SELECT data,digest FROM append_summary WHERE period=?", period).Scan(&data, &digest)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		sum := sha256.Sum256(data)
		var prior savedSummary
		if !bytes.Equal(digest, sum[:]) || json.Unmarshal(data, &prior) != nil {
			return false, nil
		}
		s := newSnapshot(period, now)
		for i := range added {
			s.add(&added[i], groupOf(&added[i]))
		}
		if !s.extend(&prior, old) {
			return false, nil
		}
		if period == usage.Today {
			if err = s.advanceComparison(ctx, tx, old.Updated); err != nil {
				return false, err
			}
		}
		if err = saveSummary(ctx, tx, s); err != nil {
			return false, err
		}
		p := s.finish()
		p.Clears = clears
		for _, r := range added {
			if r.Session != "" && !slices.Contains(p.SessionAgents, r.Agent) {
				p.SessionAgents = append(p.SessionAgents, r.Agent)
			}
		}
		slices.Sort(p.SessionAgents)
		raw, err := json.Marshal(p)
		if err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE publication SET page=? WHERE period=?", raw, period); err != nil {
			return false, err
		}
	}
	if err = writeFacts(ctx, tx, len(added), func(i int) Request { return added[i] }, nil, now.Location(), nil, true); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE revision SET generation=generation+1 WHERE id=1"); err != nil {
		return false, err
	}
	if err = savePosition(ctx, tx, state.background, off, hash); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE probe_cache SET stamp=? WHERE id=1", state.gateway); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE input_state SET stamp=? WHERE id=1", stamp); err != nil {
		return false, err
	}
	if clearDigest() != clears {
		return false, ErrScopeChanged
	}
	return true, tx.Commit()
}
