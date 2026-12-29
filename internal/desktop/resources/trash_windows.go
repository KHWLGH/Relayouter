package resources

import (
	"bytes"
	"errors"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows file modes alone don't protect MCP credentials, environment values
// or hook commands. Bind each record to this user and its opaque directory ID.
func protectRecord(data []byte, id string, seal bool) ([]byte, error) {
	if len(data) == 0 || uint64(len(data)) > math.MaxUint32 {
		return nil, errors.New("回收站记录长度无效")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	context := []byte("Relayouter.resource-trash.v1/" + id)
	entropy := windows.DataBlob{Size: uint32(len(context)), Data: &context[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, errors.New("当前 Windows 用户无法保护或读取此回收站记录")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return bytes.Clone(buf), nil
}

// File IDs survive a rename on the same volume. Open the reparse point
// itself so a junction can be identified even while its target is offline.
func entryID(path string) ([3]uint32, error) {
	var id [3]uint32
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return id, err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return id, err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return id, err
	}
	return [3]uint32{info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow}, nil
}

// Without REPLACE_EXISTING the filesystem also checks for a conflicting
// destination between the preflight and the move, including for junctions.
func moveExclusive(from, to string) error {
	src, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(src, dst, windows.MOVEFILE_WRITE_THROUGH)
}
