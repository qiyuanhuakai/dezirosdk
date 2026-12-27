package testrepo

import (
	"debug/elf"
	"encoding/binary"
)

// AppImage creates an inert ELF with no program headers or executable code.
func AppImage(route string, machine elf.Machine) []byte {
	b := make([]byte, 1200+4*64)
	copy(b, []byte("\x7fELF\x02\x01\x01\x00AI\x02"))
	le := binary.LittleEndian
	le.PutUint16(b[16:], uint16(elf.ET_DYN))
	le.PutUint16(b[18:], uint16(machine))
	le.PutUint32(b[20:], 1)
	le.PutUint64(b[40:], 1200)
	le.PutUint16(b[52:], 64)
	le.PutUint16(b[58:], 64)
	le.PutUint16(b[60:], 3)
	le.PutUint16(b[62:], 1)
	copy(b[64:], route)
	strings := []byte("\x00.shstrtab\x00.upd_info\x00")
	copy(b[1100:], strings)
	set := func(i, name, kind, offset, size int) {
		h := b[1200+i*64:]
		le.PutUint32(h, uint32(name))
		le.PutUint32(h[4:], uint32(kind))
		le.PutUint64(h[24:], uint64(offset))
		le.PutUint64(h[32:], uint64(size))
	}
	set(1, 1, int(elf.SHT_STRTAB), 1100, len(strings))
	set(2, 11, int(elf.SHT_PROGBITS), 64, 1024)
	return b
}
