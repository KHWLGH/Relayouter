package modelbackup

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
)

// Older Magpie clients can still open the unmodified core envelope. Bind
// the optional second sealed payload to the authenticated producer string
// so stripping or swapping it is detected by Relayouter.
const marker = " + relayouter-models-v1/"

func Seal(b backup.Bundle, pass string) ([]byte, error) {
	b = keyless(b)
	r, err := Read()
	if err != nil {
		return nil, err
	}
	if r.Empty() {
		return backup.Seal(b, pass)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	extra, err := backup.SealData(raw, pass)
	if err != nil {
		return nil, err
	}
	b.App += marker + fmt.Sprintf("%x", sha256.Sum256(extra))
	core, err := backup.Seal(b, pass)
	if err != nil {
		return nil, err
	}
	return appendField(core, extra)
}

func appendField(core, extra []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(core, &fields) != nil || fields == nil {
		return nil, backup.ErrCorrupt
	}
	data, err := json.Marshal(extra)
	if err != nil {
		return nil, err
	}
	fields["relayouterModels"] = data
	return json.Marshal(fields)
}

func Open(data []byte, pass string) (backup.Bundle, Records, error) {
	b, err := backup.Open(data, pass)
	if err != nil {
		return backup.Bundle{}, Records{}, err
	}
	var r Records
	var field struct {
		Models []byte `json:"relayouterModels"`
	}
	if json.Unmarshal(edit.TrimBOM(data), &field) != nil {
		return b, r, backup.ErrCorrupt
	}
	producer, hash, ok := strings.Cut(b.App, marker)
	if !ok && field.Models == nil {
		return b, r, nil
	}
	if !ok || hash != fmt.Sprintf("%x", sha256.Sum256(field.Models)) {
		return b, r, backup.ErrCorrupt
	}
	raw, err := backup.OpenData(field.Models, pass)
	if err != nil {
		return b, r, err
	}
	if decode(raw, &r) != nil || !r.valid() {
		return b, Records{}, errInvalid
	}
	b.App = producer
	return b, r, nil
}
