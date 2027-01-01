package stats

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"math"
)

// daily.sums holds complete hourSum records followed by a CRC. Keep the
// field order stable within a version. Only fields written by aggregate.add
// belong here. Older days remain readable as JSON until they change.
const hourFormat = "RH\x01"

var errHourData = errors.New("invalid hourly statistics")

func (g *groupKey) fields() [8]*string {
	return [8]*string{&g.Source, &g.Model, &g.Provider, &g.Agent, &g.Account, &g.Caller, &g.Purpose, &g.Answer}
}

func (h *hourSum) counters() [16]*int {
	a := &h.Sum
	return [16]*int{&h.Rows, &a.Calls, &a.Errors, &a.Retried, &a.Canceled, &a.Loops,
		&a.Input, &a.Output, &a.CacheRead, &a.CacheWrite, &a.CacheWrite1h, &a.CacheUnknown,
		&a.Reasoning, &a.Unpriced, &a.Credited, &a.Timed}
}

func marshalHours(bins []hourSum) ([]byte, error) {
	buf := make([]byte, 0, 144*len(bins)+8)
	buf = append(buf, hourFormat...)
	for i := range bins {
		h := &bins[i]
		a := &h.Sum
		fields := h.Group.fields()
		for _, s := range fields {
			buf = binary.AppendVarint(buf, int64(len(*s)))
		}
		for _, s := range fields {
			buf = append(buf, *s...)
		}
		for _, n := range h.counters() {
			buf = binary.AppendVarint(buf, int64(*n))
		}
		for _, n := range [...]int64{h.Last, a.TTFT, a.UpBytes, a.DownBytes} {
			buf = binary.AppendVarint(buf, n)
		}
		for _, v := range [...]float64{a.Cost, a.Credits} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, errHourData
			}
			buf = binary.LittleEndian.AppendUint64(buf, math.Float64bits(v))
		}
		// One observation preserves the exact rate. Multiple observations
		// store signed logarithmic buckets whose counts sum to Count.
		for _, r := range [...]rateCounts{a.Measured, a.Estimated} {
			buf = binary.AppendVarint(buf, int64(r.Count))
			if r.Count == 1 {
				if !(r.Single > 0) || math.IsInf(r.Single, 0) {
					return nil, errHourData
				}
				buf = binary.LittleEndian.AppendUint64(buf, math.Float64bits(r.Single))
			}
			for bucket, n := range r.Bins {
				buf = binary.AppendVarint(buf, int64(bucket))
				buf = binary.AppendVarint(buf, int64(n))
			}
		}
	}
	return binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf)), nil
}

// Never allocate based on a length or histogram size read from disk.
type hourReader struct {
	data []byte
	err  error
}

func (r *hourReader) integer() int64 {
	n, size := binary.Varint(r.data)
	if size <= 0 {
		r.err = errHourData
		return 0
	}
	r.data = r.data[size:]
	return n
}

func (r *hourReader) count() int {
	n := r.integer()
	if int64(int(n)) != n {
		r.err = errHourData
	}
	return int(n)
}

func (r *hourReader) number() float64 {
	if len(r.data) < 8 {
		r.err = errHourData
		return 0
	}
	n := math.Float64frombits(binary.LittleEndian.Uint64(r.data))
	r.data = r.data[8:]
	if math.IsNaN(n) || math.IsInf(n, 0) {
		r.err = errHourData
	}
	return n
}

func (r *hourReader) rates(rows int) rateCounts {
	v := rateCounts{Count: r.count()}
	switch {
	case v.Count < 0 || v.Count > rows:
		r.err = errHourData
	case v.Count == 1:
		v.Single = r.number()
		if v.Single <= 0 {
			r.err = errHourData
		}
	case v.Count > 1:
		v.Bins = make(map[int]int)
		for left := v.Count; left > 0; {
			bucket, n := r.count(), r.count()
			if n <= 0 || n > left || v.Bins[bucket] != 0 {
				r.err = errHourData
				break
			}
			v.Bins[bucket] = n
			left -= n
		}
	}
	return v
}

// Copy the group once. A model or agent retained in the resulting report
// must not hold on to an entire day's SQLite buffer.
func (r *hourReader) group(g *groupKey) error {
	fields := g.fields()
	var ends [len(fields)]int
	total := 0
	for i := range fields {
		n := r.count()
		if n < 0 || n > len(r.data)-total {
			return errHourData
		}
		total += n
		ends[i] = total
	}
	text := string(r.data[:total])
	r.data = r.data[total:]
	start := 0
	for i, s := range fields {
		*s = text[start:ends[i]]
		start = ends[i]
	}
	return r.err
}

// The hour passed to visit is valid only until the callback returns.
func decodeHours(raw []byte, visit func(*hourSum)) error {
	if len(raw) == 0 || raw[0] != hourFormat[0] {
		var bins []hourSum
		if err := json.Unmarshal(raw, &bins); err != nil {
			return err
		}
		for i := range bins {
			visit(&bins[i])
		}
		return nil
	}
	end := len(raw) - 4
	if end < len(hourFormat) || string(raw[:len(hourFormat)]) != hourFormat ||
		binary.LittleEndian.Uint32(raw[end:]) != crc32.ChecksumIEEE(raw[:end]) {
		return errHourData
	}
	r := hourReader{data: raw[len(hourFormat):end]}
	var h hourSum
	for len(r.data) > 0 {
		h = hourSum{}
		if err := r.group(&h.Group); err != nil {
			return err
		}
		for _, n := range h.counters() {
			*n = r.count()
		}
		a := &h.Sum
		h.Last, a.TTFT, a.UpBytes, a.DownBytes = r.integer(), r.integer(), r.integer(), r.integer()
		a.Cost, a.Credits = r.number(), r.number()
		a.Measured, a.Estimated = r.rates(h.Rows), r.rates(h.Rows)
		if r.err != nil || h.Rows <= 0 {
			return errHourData
		}
		visit(&h)
	}
	return nil
}
