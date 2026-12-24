//go:build darwin && !ios

package plugin

import (
	"encoding/binary"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego"
)

func validFSPath(string) bool { return true }

var getattrlist func(string, *[6]uint32, *byte, uintptr, uint32) int32

func init() {
	purego.RegisterLibFunc(&getattrlist, purego.RTLD_DEFAULT, "getattrlist")
}

// Ask for ATTR_CMN_NAME on the directory entry itself. This preserves the
// volume's actual spelling without opening a device or FIFO for reading.
func diskPath(path string) (string, error) {
	const attrBitMapCount = 5
	const attrCmnName = 1
	const fsoptNoFollow = 1
	attrs := [6]uint32{attrBitMapCount, attrCmnName}
	var buf [4096]byte
	if getattrlist(path, &attrs, &buf[0], uintptr(len(buf)), fsoptNoFollow) != 0 {
		return "", os.ErrPermission
	}
	// The returned length precedes an attrreference_t relative to byte 4.
	size := int(binary.NativeEndian.Uint32(buf[:4]))
	start := 4 + int(binary.NativeEndian.Uint32(buf[4:8]))
	end := start + int(binary.NativeEndian.Uint32(buf[8:12]))
	if start < 12 || end <= start+1 || end > size || size > len(buf) || buf[end-1] != 0 {
		return "", os.ErrInvalid
	}
	return filepath.Join(filepath.Dir(path), string(buf[start:end-1])), nil
}
