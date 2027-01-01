//go:build windows

package scanner

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestDecodeDataRunsPositiveNegativeAndSparse(t *testing.T) {
	// Run 1: header 0x21 (len=1, off=2), count=16, delta=+0x0100
	// Run 2: header 0x11 (len=1, off=1), count=8, delta=-16 (0xF0)
	// Run 3: header 0x01 (len=1, off=0), count=4, sparse
	raw := []byte{0x21, 0x10, 0x00, 0x01, 0x11, 0x08, 0xF0, 0x01, 0x04, 0x00}
	runs := decodeDataRuns(raw)
	if len(runs) != 3 {
		t.Fatalf("expected 3 runs, got %d: %+v", len(runs), runs)
	}
	if runs[0].lcn != 0x100 || runs[0].count != 16 {
		t.Fatalf("unexpected run 0: %+v", runs[0])
	}
	if runs[1].lcn != 0x100-16 || runs[1].count != 8 {
		t.Fatalf("unexpected run 1: %+v", runs[1])
	}
	if runs[2].lcn != -1 || runs[2].count != 4 {
		t.Fatalf("unexpected run 2: %+v", runs[2])
	}
}

func TestParseMFTRecordWithFixupAndResidentData(t *testing.T) {
	rec := make([]byte, 1024)
	copy(rec[0:4], "FILE")
	binary.LittleEndian.PutUint16(rec[4:6], 48)   // USA offset
	binary.LittleEndian.PutUint16(rec[6:8], 3)    // USA count (seq + 2 sectors)
	binary.LittleEndian.PutUint16(rec[20:22], 56) // first attr offset
	binary.LittleEndian.PutUint16(rec[22:24], ntfsRecInUse)

	// USA sequence value & original end-of-sector bytes.
	binary.LittleEndian.PutUint16(rec[48:50], 0xABCD)
	binary.LittleEndian.PutUint16(rec[50:52], 0x0000)
	binary.LittleEndian.PutUint16(rec[52:54], 0x0000)
	binary.LittleEndian.PutUint16(rec[510:512], 0xABCD)
	binary.LittleEndian.PutUint16(rec[1022:1024], 0xABCD)

	// $FILE_NAME attribute at offset 56 (resident)
	nameU16 := utf16.Encode([]rune("test.bin"))
	fnValLen := 66 + len(nameU16)*2
	fnAttrLen := (24 + fnValLen + 7) &^ 7
	off := 56
	binary.LittleEndian.PutUint32(rec[off:off+4], ntfsAttrFileName)
	binary.LittleEndian.PutUint32(rec[off+4:off+8], uint32(fnAttrLen))
	rec[off+8] = 0 // resident
	binary.LittleEndian.PutUint16(rec[off+20:off+22], 24)
	p := off + 24
	binary.LittleEndian.PutUint64(rec[p:p+8], ntfsRootRecID)
	rec[p+64] = byte(len(nameU16))
	rec[p+65] = 1 // Win32 namespace
	for i, c := range nameU16 {
		binary.LittleEndian.PutUint16(rec[p+66+i*2:p+66+i*2+2], c)
	}
	off += fnAttrLen

	// $DATA attribute (resident, 42 bytes)
	dataAttrLen := 32
	binary.LittleEndian.PutUint32(rec[off:off+4], ntfsAttrData)
	binary.LittleEndian.PutUint32(rec[off+4:off+8], uint32(dataAttrLen))
	rec[off+8] = 0 // resident
	binary.LittleEndian.PutUint32(rec[off+16:off+20], 42)
	off += dataAttrLen

	binary.LittleEndian.PutUint32(rec[off:off+4], ntfsAttrEnd)

	e, ok := parseMFTRecord(rec, 512)
	if !ok {
		t.Fatalf("expected MFT record to parse")
	}
	if e.name != "test.bin" || e.parent != ntfsRootRecID || e.size != 42 {
		t.Fatalf("unexpected parsed entry: %+v", e)
	}
}
