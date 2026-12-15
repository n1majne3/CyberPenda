package finding

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func pngHeader(width, height uint32) []byte {
	var output bytes.Buffer
	output.Write([]byte{137, 80, 78, 71, 13, 10, 26, 10})
	data := make([]byte, 13)
	binary.BigEndian.PutUint32(data[0:4], width)
	binary.BigEndian.PutUint32(data[4:8], height)
	data[8], data[9] = 8, 2
	_ = binary.Write(&output, binary.BigEndian, uint32(13))
	output.WriteString("IHDR")
	output.Write(data)
	checksum := crc32.ChecksumIEEE(append([]byte("IHDR"), data...))
	_ = binary.Write(&output, binary.BigEndian, checksum)
	return output.Bytes()
}

func TestManagedImageTypeRejectsPixelBombs(t *testing.T) {
	if mediaType, extension, ok := ManagedImageType(pngHeader(1, 1)); !ok || mediaType != "image/png" || extension != ".png" {
		t.Fatalf("valid PNG header rejected: %q %q %v", mediaType, extension, ok)
	}
	if _, _, ok := ManagedImageType(pngHeader(30000, 30000)); ok {
		t.Fatal("oversized PNG accepted")
	}
}
