package stats

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestHourlyFormatUpgradeAndRollback(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	config := settings.Defaults()
	config.TimeZone = "UTC"
	if err := settings.Save(config); err != nil {
		t.Fatal(err)
	}
	zone := usage.Zone("")
	now := time.Now().In(zone)
	var ledger bytes.Buffer
	var days []string
	for i := range 2 {
		at := time.Date(now.Year(), now.Month(), now.Day()-2-i, 12, 15, 0, 0, zone)
		days = append(days, at.Format(time.DateOnly))
		if err := json.NewEncoder(&ledger).Encode(usage.Record{Time: at, Source: usage.SourceGateway,
			Agent: "test", Model: "demo", Provider: "local", Status: 200, Input: 17}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(usage.Path()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usage.Path(), ledger.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := x.Refresh(t.Context(), false, nil); err != nil {
		t.Fatal(err)
	}
	// The last JSON reader and early binary builds both wrote version
	// 18 pages and version 15 day digests. A single file can have both.
	const jsonPageVersion, jsonDayVersion = 18, 15
	legacyDigest := func(day string) []byte {
		t.Helper()
		var detail []byte
		if err := x.db.QueryRow("SELECT detail FROM facts WHERE day=?", day).Scan(&detail); err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		fmt.Fprintf(h, "%d/%s/", jsonDayVersion, zone.String())
		h.Write(append(detail, '\n'))
		return h.Sum(nil)
	}
	for i, day := range days {
		var data []byte
		if err := x.db.QueryRow("SELECT sums FROM daily WHERE day=?", day).Scan(&data); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			var bins []hourSum
			if err := decodeHours(data, func(h *hourSum) { bins = append(bins, *h) }); err != nil {
				t.Fatal(err)
			}
			var err error
			if data, err = json.Marshal(bins); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := x.db.Exec("UPDATE daily SET digest=?,sums=? WHERE day=?", legacyDigest(day), data, day); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := x.db.Exec(`UPDATE revision SET generation=generation+1;
		UPDATE publication SET page=json_set(page,'$.Version',?)`, jsonPageVersion); err != nil {
		t.Fatal(err)
	}
	period, ok := usage.RangeOf(days[1], days[0])
	if !ok {
		t.Fatal("invalid fixture range")
	}
	q := Query{Period: period}
	if _, err := x.Read(t.Context(), q); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("mixed version accepted without rebuilding: %v", err)
	}
	if err := x.Refresh(t.Context(), false, nil); err != nil {
		t.Fatal(err)
	}
	if p, err := x.Read(t.Context(), q); err != nil || p.Sum.Calls != 2 || p.Sum.Tokens != 34 {
		t.Fatalf("wrong rebuilt range: %v, %+v", err, p)
	}
	// A downgrade must reject the publication and rewrite every day.
	if p := allRows(t, x, Query{}); p.Version == jsonPageVersion {
		t.Fatal("JSON-only reader would accept a binary publication")
	}
	for _, day := range days {
		one, valid := usage.RangeOf(day, day)
		p, err := x.Read(t.Context(), Query{Period: one, Model: "demo"})
		if !valid || err != nil || p.Sum.Calls != 1 || p.Sum.Tokens != 17 ||
			p.Total != 1 || p.Selection.Calls != 1 || p.Selection.Tokens != 17 {
			t.Fatalf("daily summary and filter differ for %s: %v, %+v", day, err, p)
		}
		var digest, sums []byte
		if err := x.db.QueryRow("SELECT digest,sums FROM daily WHERE day=?", day).Scan(&digest, &sums); err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(digest, legacyDigest(day)) || !bytes.HasPrefix(sums, []byte(hourFormat)) {
			t.Fatal("JSON-only publisher would keep an incompatible day", day)
		}
	}
	if raw, err := os.ReadFile(usage.Path()); err != nil || !bytes.Equal(raw, ledger.Bytes()) {
		t.Fatal("index migration altered the source ledger", err)
	}
}

func hourFixture() hourSum {
	h := hourSum{
		Group: groupKey{Source: "through", Model: "模型", Provider: "provider", Agent: "agent",
			Account: "account-id", Caller: "caller-id", Purpose: "chat", Answer: "answer"},
		Last: 1741234567891234567,
	}
	credits := 1.25
	for _, r := range []Request{
		{Input: 13, Output: 17, Read: 19, Write: 23, WriteHour: 3, Reasoning: 7,
			UpBytes: 1 << 29, DownBytes: 1 << 30, Attempt: 2, TTFT: 315, TPS: .125,
			Priced: true, Cost: .012345678, Credits: &credits},
		{Input: 37, Output: 5, CacheUnknown: true, TPS: 40.7},
		{Input: 101, Status: "失败", Reason: usage.LoopErrType},
		{Status: "取消"},
		{Status: "转交", FloorTPS: .87654321},
	} {
		h.Rows++
		h.Sum.add(&r)
	}
	return h
}

func TestMixedHourlyFormats(t *testing.T) {
	x := testIndex(t)
	h := hourFixture()
	now := time.Unix(0, h.Last).UTC()
	yesterday := h
	yesterday.Last = now.Add(-24 * time.Hour).UnixNano()
	today, err := marshalHours([]hourSum{h})
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal([]hourSum{yesterday})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.db.Exec(`INSERT INTO daily VALUES(?,X'',?),(?,X'',?)`,
		now.Format(time.DateOnly), today, now.Add(-24*time.Hour).Format(time.DateOnly), legacy); err != nil {
		t.Fatal(err)
	}
	tx, err := x.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, n := range []int{1, 2} {
		var got []hourSum
		from := now.Add(-time.Duration(n-1) * 24 * time.Hour)
		err := visitHours(t.Context(), tx, from, now.Add(time.Nanosecond), func(h *hourSum) { got = append(got, *h) })
		if err != nil || !reflect.DeepEqual(got, []hourSum{h, yesterday}[:n]) {
			t.Fatalf("hour sums changed across formats: %v, %+v", err, got)
		}
	}
}

func TestInvalidHourData(t *testing.T) {
	h := hourFixture()
	data, err := marshalHours([]hourSum{h})
	if err != nil {
		t.Fatal(err)
	}
	check := func(raw []byte) {
		t.Helper()
		if err := decodeHours(raw, func(*hourSum) { t.Fatal("visited corrupt hour") }); err == nil {
			t.Fatal("accepted invalid hourly data")
		}
	}
	for i := range data {
		check(data[:i])
	}
	data[2]++
	check(data)
	// Exercise bounds checks even when the checksum matches.
	for _, b := range [][]byte{binary.AppendVarint(nil, math.MaxInt64), bytes.Repeat([]byte{0xff}, 12),
		data[len(hourFormat) : len(data)-5]} {
		buf := append([]byte(hourFormat), b...)
		check(binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf)))
	}
	h.Sum.Cost = math.NaN()
	if _, err := marshalHours([]hourSum{h}); err == nil {
		t.Fatal("accepted non-finite aggregate")
	}
}

func BenchmarkHourCodec(b *testing.B) {
	bins := make([]hourSum, 24*16)
	for i := range bins {
		bins[i] = hourFixture()
	}
	for _, codec := range []struct {
		name string
		pack func([]hourSum) ([]byte, error)
	}{
		{"JSON", func(bins []hourSum) ([]byte, error) { return json.Marshal(bins) }},
		{"binary", marshalHours},
	} {
		b.Run(codec.name+"/encode", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := codec.pack(bins); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(codec.name+"/decode", func(b *testing.B) {
			data, err := codec.pack(bins)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := decodeHours(data, func(*hourSum) {}); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(data)), "bytes/day")
		})
	}
}
