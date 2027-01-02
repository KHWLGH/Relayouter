package desktop

import (
	"testing"
	"time"

	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestRefreshBatch(t *testing.T) {
	start := time.Unix(100000, 0)
	write := stats.SourceFile{Path: "usage.jsonl", Size: 1}
	var first refreshBatch
	if first.ready(start, stats.SourceFile{}) || !first.ready(start, write) {
		t.Fatal("first change must wake an idle monitor")
	}
	burst := refreshBatch{until: start.Add(30 * time.Second)}
	for i := 1; i <= 6; i++ {
		write.Size++
		if burst.ready(start.Add(time.Duration(i)*5*time.Second), write) != (i == 6) {
			t.Fatal("unbounded or premature refresh", i)
		}
	}
	quiet := refreshBatch{until: start.Add(30 * time.Second)}
	if quiet.ready(start, write) || quiet.ready(start.Add(5*time.Second), write) || !quiet.ready(start.Add(10*time.Second), write) {
		t.Fatal("missed quiet tail")
	}
	if quiet.ready(start.Add(time.Minute), stats.SourceFile{}) {
		t.Fatal("empty poll refreshed the index")
	}
}
