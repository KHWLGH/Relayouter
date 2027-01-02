// Package configjson carries newer Magpie fields through typed edits.
package configjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/steady"
)

// MarshalFile runs at Magpie's serialization point after KeepEdited. If a
// crash zeroed the file, carry fields from the same generation Magpie read.
func MarshalFile[T any](path string, next T) ([]byte, error) {
	raw, err := steady.ReadFile(path)
	if err == nil && !lastgood.Edited(raw) {
		raw, err = steady.ReadFile(lastgood.Bak(path))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return Marshal(raw, next)
}

// Marshal compares the original document with what the current engine
// understood before the edit. A known field removed by the edit must stay
// absent, even when its zero value is omitted from the new JSON.
func Marshal[T any](raw []byte, next T) ([]byte, error) {
	out, err := json.MarshalIndent(next, "", "  ")
	if err != nil || len(raw) == 0 {
		return out, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var old T
	if err := json.Unmarshal(raw, &old); err != nil {
		return nil, err
	}
	known, err := json.MarshalIndent(old, "", "  ")
	if err != nil {
		return nil, err
	}
	if bytes.Equal(bytes.TrimSpace(raw), known) {
		return out, nil
	}
	var docs [3]any
	for i, b := range [][]byte{raw, known, out} {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if err := d.Decode(&docs[i]); err != nil {
			return nil, err
		}
	}
	var merge merger
	merge.keep(docs[0], docs[1], docs[2])
	if merge.ambiguous {
		return nil, errors.New("cannot safely match configuration entries with unknown fields")
	}
	if !merge.changed {
		return out, nil // keep Magpie's field order on ordinary files
	}
	return json.MarshalIndent(docs[2], "", "  ")
}

type merger struct {
	changed, ambiguous bool
}

func (m *merger) keep(raw, known, next any) {
	switch src := raw.(type) {
	case map[string]any:
		before, _ := known.(map[string]any)
		after, _ := next.(map[string]any)
		if before == nil || after == nil {
			return
		}
		for name, field := range src {
			name = fieldName(name, before, after)
			v, read := before[name]
			w, written := after[name]
			if !read && !written {
				after[name] = field
				m.changed = true
			} else if read && written {
				m.keep(field, v, w)
			}
		}
	case []any:
		before, _ := known.([]any)
		after, _ := next.([]any)
		if len(before) != len(src) || len(after) == 0 || reflect.DeepEqual(src, before) {
			return
		}
		// History can legitimately repeat an ID. An untouched list keeps
		// every record in place, even where the ID alone is ambiguous.
		if reflect.DeepEqual(before, after) {
			for i := range src {
				m.keep(src[i], before[i], after[i])
			}
			return
		}
		old, current := records(before), records(after)
		newAnonymous := false
		for id, i := range current {
			j, ok := old[id]
			if i < 0 || ok && j < 0 {
				if ok {
					m.ambiguous = true
				}
				continue
			}
			if !ok && len(before) == len(after) {
				// Rename and RenameGroup change the ID in place and
				// append its previous value to was / former.
				if prev := priorID(after[i]); prev != "" {
					_, stillPresent := current[prev]
					j, ok = old[prev]
					ok = ok && j == i && !stillPresent
				}
			}
			if ok {
				m.keep(src[j], before[j], after[i])
			} else if strings.HasPrefix(id, "{") {
				newAnonymous = true
			}
		}
		// An anonymous row disappeared and another appeared. If the old
		// row held fields we cannot read, neither guess nor erase them.
		if newAnonymous {
			for id, i := range old {
				if _, kept := current[id]; !kept && strings.HasPrefix(id, "{") && (i < 0 || !reflect.DeepEqual(src[i], before[i])) {
					m.ambiguous = true
				}
			}
		}
	}
}

// encoding/json accepts case-insensitive struct fields. A zero field
// omitted from the previous encoding might now have a non-zero value.
func fieldName(name string, before, after map[string]any) string {
	if _, ok := before[name]; ok {
		return name
	}
	for _, fields := range []map[string]any{before, after} {
		for key := range fields {
			if strings.EqualFold(name, key) {
				return key
			}
		}
	}
	return name
}

func priorID(row any) string {
	obj, _ := row.(map[string]any)
	for _, name := range []string{"was", "former"} {
		if ids, _ := obj[name].([]any); len(ids) > 0 {
			if id, _ := ids[len(ids)-1].(string); id != "" {
				return "id:" + id
			}
		}
	}
	return ""
}

// Providers and groups have IDs, secondary keys their own key, search
// services a vendor. Only match anonymous records that are unchanged.
// Position alone can move private fields onto a replacement credential.
func records(rows []any) map[string]int {
	index := make(map[string]int)
	for i, row := range rows {
		obj, ok := row.(map[string]any)
		if !ok {
			continue
		}
		id := ""
		for _, name := range []string{"id", "vendor", "key"} {
			if v, _ := obj[name].(string); v != "" {
				id = name + ":" + v
				break
			}
		}
		if id == "" {
			b, _ := json.Marshal(obj)
			id = string(b)
		}
		if _, duplicate := index[id]; duplicate {
			i = -1
		}
		index[id] = i
	}
	return index
}
