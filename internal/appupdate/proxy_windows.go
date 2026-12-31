package appupdate

import (
	"bytes"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A custom URL may contain both a username and a password. Windows file
// modes alone do not protect them. Bind the record to the current user.
func protectProxy(data []byte, seal bool) ([]byte, error) {
	if len(data) == 0 || uint64(len(data)) > math.MaxUint32 {
		return nil, errProxyRead
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	purpose := []byte("Relayouter.update-proxy.v1")
	entropy := windows.DataBlob{Size: uint32(len(purpose)), Data: &purpose[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return bytes.Clone(buf), nil
}
