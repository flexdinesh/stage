package consumer

import (
	"debug/macho"
	"encoding/binary"
	"os"
)

func nativeProgram(f *os.File) bool {
	var magic [4]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil {
		return false
	}
	return binary.LittleEndian.Uint32(magic[:]) == macho.Magic64 ||
		binary.BigEndian.Uint32(magic[:]) == macho.MagicFat
}
