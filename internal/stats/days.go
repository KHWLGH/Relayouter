package stats

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"iter"
	"time"
)

// The same bytes are hashed for incremental verification and sliced into
// request details for SQLite. Offsets include Encoder's trailing newline.
type encodedDay struct {
	day    string
	rows   []Request
	data   bytes.Buffer
	starts []int
	digest []byte
	sums   []byte
}

func dayDigest(data []byte, zone *time.Location) []byte {
	h := sha256.New()
	fmt.Fprintf(h, "%d/%s/", dailyVersion, zone.String())
	h.Write(data)
	return h.Sum(nil)
}

// A cold load always needs every day's details and hourly summaries.
// Prepare the next day while the writer inserts the current one. Updates
// use a single buffer and wait for the digest check before computing sums.
func prepareDays(ctx context.Context, next func() (Request, bool), zone *time.Location, cold bool) iter.Seq2[*encodedDay, error] {
	return func(yield func(*encodedDay, error) bool) {
		req, more := next()
		fill := func(ctx context.Context, b *encodedDay) error {
			t := req.At.In(zone)
			b.day = t.Format(time.DateOnly)
			year, month, day := t.Date()
			b.rows = b.rows[:0]
			b.data.Reset()
			b.starts = b.starts[:0]
			encoder := json.NewEncoder(&b.data)
			for more {
				// A local midnight can be skipped or repeated. Compare the
				// date of each instant instead of constructing that midnight.
				y, m, d := req.At.In(zone).Date()
				if y != year || m != month || d != day {
					break
				}
				if len(b.rows)%1024 == 0 && ctx.Err() != nil {
					return ctx.Err()
				}
				b.starts = append(b.starts, b.data.Len())
				if err := encoder.Encode(&req); err != nil {
					return err
				}
				b.rows = append(b.rows, req)
				req, more = next()
			}
			b.starts = append(b.starts, b.data.Len())
			b.digest = dayDigest(b.data.Bytes(), zone)
			if cold {
				var err error
				b.sums, err = encodeHours(b.rows, zone)
				return err
			}
			return nil
		}
		if !cold {
			var block encodedDay
			for more {
				err := fill(ctx, &block)
				if !yield(&block, err) || err != nil {
					break
				}
			}
			return
		}
		ctx, cancel := context.WithCancel(ctx)
		ready := make(chan *encodedDay)
		done := make(chan struct{})
		var err error
		go func() {
			defer close(done)
			defer close(ready)
			// An unbuffered handoff guarantees the previous block is no
			// longer in use when the writer accepts the next one.
			var pair [2]encodedDay
			for i := 0; more; i++ {
				block := &pair[i%2]
				if err = fill(ctx, block); err != nil {
					return
				}
				select {
				case ready <- block:
				case <-ctx.Done():
					err = ctx.Err()
					return
				}
			}
		}()
		defer func() {
			cancel()
			<-done
		}()
		for block := range ready {
			if !yield(block, nil) {
				return
			}
		}
		if err != nil {
			yield(nil, err)
		}
	}
}

// A new batch precedes the old bytes in a newest-first projection.
// Keep the original digest followed by one length and digest per prepend.
// On the next full pass verify each slice and collapse the chain. Older
// readers just see an unfamiliar digest and rebuild that day.
func appendDigest(prior, data []byte, zone *time.Location) []byte {
	return append(binary.LittleEndian.AppendUint64(prior, uint64(len(data))), dayDigest(data, zone)...)
}

func sameDay(previous, data []byte, zone *time.Location) bool {
	const part = 8 + sha256.Size
	for len(previous) >= sha256.Size+part {
		i := len(previous) - part
		n := binary.LittleEndian.Uint64(previous[i:])
		if n > uint64(len(data)) || !bytes.Equal(previous[i+8:], dayDigest(data[:n], zone)) {
			return false
		}
		previous, data = previous[:i], data[n:]
	}
	return len(previous) == sha256.Size && bytes.Equal(previous, dayDigest(data, zone))
}
