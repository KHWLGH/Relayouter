package configjson

import (
	"bytes"
	"encoding/json"
	"testing"
)

type key struct {
	Key string `json:"key"`
	Off bool   `json:"off,omitempty"`
}

type entry struct {
	ID    string         `json:"id"`
	Keys  []key          `json:"keys,omitempty"`
	Hints map[string]key `json:"hints,omitempty"`
}

type config struct {
	Rows []entry `json:"rows"`
	Off  bool    `json:"off,omitempty"`
}

func TestPreserveAcrossEdits(t *testing.T) {
	raw := `{
		"rows":[
			{"id":"one","x":"a","keys":[{"key":"a","x":1},{"key":"b","x":2,"off":true},{"key":"c","x":3}],
			 "hints":{"h":{"key":"a","x":{"amount":9007199254740993}},"gone":{"key":"gone","x":99}}},
			{"id":"two","x":"b","keys":[{"key":"a","x":4}]},
			{"id":"gone","x":"gone"}
		],
		"off":true,"x":[null,{},1e999]
	}`
	next := config{Rows: []entry{
		{ID: "two", Keys: []key{{Key: "a", Off: true}}},
		{ID: "one", Keys: []key{{Key: "b"}, {Key: "a"}, {Key: "new"}}, Hints: map[string]key{"h": {Key: "a", Off: true}}},
		{ID: "new"},
	}}
	b, err := Marshal([]byte("\xef\xbb\xbf"+raw), next)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
		"rows":[
			{"id":"two","keys":[{"key":"a","off":true,"x":4}],"x":"b"},
			{"hints":{"h":{"key":"a","off":true,"x":{"amount":9007199254740993}}},"id":"one","keys":[{"key":"b","x":2},{"key":"a","x":1},{"key":"new"}],"x":"a"},
			{"id":"new"}
		],
		"x":[null,{},1e999]
	}`
	var got, expected bytes.Buffer
	if json.Compact(&got, b) != nil || json.Compact(&expected, []byte(want)) != nil || !bytes.Equal(got.Bytes(), expected.Bytes()) {
		t.Fatalf("unexpected merge: %s", b)
	}
}

func TestOrdinaryConfig(t *testing.T) {
	next := config{Rows: []entry{{ID: "one", Keys: []key{{Key: "a", Off: true}}}}}
	want, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{nil, want, []byte(`{"rows":[],"off":true}`)} {
		if b, err := Marshal(raw, next); err != nil || !bytes.Equal(b, want) {
			t.Fatalf("changed standard encoding: %s %v", b, err)
		}
	}
	for _, bad := range []string{`{"x":`, `{"rows":123}`, `{}{}`} {
		if _, err := Marshal([]byte(bad), next); err == nil {
			t.Fatal("accepted invalid source", bad)
		}
	}
}

func TestFieldCase(t *testing.T) {
	// The decoder recognizes both spellings, so retaining the original
	// spelling alongside the edit could silently put a deleted key back.
	b, err := Marshal([]byte(`{"Rows":[{"ID":"one","Keys":[{"KEY":"removed"}],"future":1}],"Off":true}`),
		config{Rows: []entry{{ID: "one"}}})
	if err != nil || bytes.Contains(b, []byte("removed")) || bytes.Contains(b, []byte("Off")) || !bytes.Contains(b, []byte("future")) {
		t.Fatalf("merged a known field as unknown: %s %v", b, err)
	}
}

func TestUntouchedHistoryWithReusedIDs(t *testing.T) {
	raw := []byte(`{"rows":[{"id":"old","extra":"first"},{"id":"old","extra":"second"}]}`)
	next := config{Off: true, Rows: []entry{{ID: "old"}, {ID: "old"}}}
	b, err := Marshal(raw, next)
	if err != nil || !bytes.Contains(b, []byte("first")) || !bytes.Contains(b, []byte("second")) {
		t.Fatalf("lost history: %s %v", b, err)
	}
	next.Rows = next.Rows[:1]
	if b, err := Marshal(raw, next); err == nil || len(b) != 0 {
		t.Fatalf("would write an ambiguous extension: %s %v", b, err)
	}
}

func TestAnonymousEditWithUnknownFields(t *testing.T) {
	type settings struct {
		Rules []struct{ Limit int }
	}
	raw := []byte(`{"Rules":[{"Limit":10,"extra":"private"}]}`)
	var next settings
	if err := json.Unmarshal(raw, &next); err != nil {
		t.Fatal(err)
	}
	next.Rules[0].Limit++
	if b, err := Marshal(raw, next); err == nil || len(b) != 0 {
		t.Fatalf("would discard an unidentified record's fields: %s %v", b, err)
	}
}

func TestOmittedZeroAliasCannotUndoEdit(t *testing.T) {
	raw := []byte(`{"rows":[{"id":"one","keys":[{"key":"a","oFF":false}]}]}`)
	next := config{Rows: []entry{{ID: "one", Keys: []key{{Key: "a", Off: true}}}}}
	b, err := Marshal(raw, next)
	if err != nil || bytes.Contains(b, []byte("oFF")) {
		t.Fatalf("duplicate spelling: %s %v", b, err)
	}
}
