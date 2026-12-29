package inspector

import (
	"testing"

	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestMaskNoticeTarget(t *testing.T) {
	testenv.IsolateMagpie(t)
	t.Setenv("MAGPIE_TEST_SANDBOX", "1")
	want, finish := maskrec.Hold(maskrec.Record{N: 1, Model: "pending"})
	defer finish("", "")
	records, more := maskRecords(want.Key, 0, maskrec.Filter{})
	if more || len(records) != 1 || records[0].Key != want.Key {
		t.Fatal("a notice for a request in flight must address its held record")
	}
	finish("local", "chosen")
	for range 55 {
		maskrec.Add(maskrec.Record{N: 1})
	}
	records, more = maskRecords(want.Key, 0, maskrec.Filter{})
	if more || len(records) != 1 || records[0].Model != "chosen" {
		t.Fatal("lost a notice target beyond the first page")
	}
	if records, more := maskRecords(0, 0, maskrec.Filter{}); len(records) != 50 || !more {
		t.Fatal("could not return to the full log")
	}
}
