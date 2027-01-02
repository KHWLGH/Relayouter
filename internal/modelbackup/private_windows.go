package modelbackup

import (
	"bytes"
	"math"
	"unsafe"

	"github.com/yetone/magpie/internal/backup"
	"golang.org/x/sys/windows"
)

// Restore points can live on a shared drive. Bind their private fields to
// this Windows user and this exact public snapshot.
func protectUndo(raw []byte, context string, seal bool) ([]byte, error) {
	if len(raw) == 0 || uint64(len(raw)) > math.MaxUint32 {
		return nil, backup.ErrCorrupt
	}
	input := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	label := []byte("Relayouter.restore.v1/" + context)
	entropy := windows.DataBlob{Size: uint32(len(label)), Data: &label[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	data := unsafe.Slice(out.Data, out.Size)
	defer clear(data)
	return bytes.Clone(data), nil
}
