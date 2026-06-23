package btrfscompsize

import (
	"testing"
)

// makeExtentBuf constructs a raw btrfs_file_extent_item buffer.
// sz specifies the buffer size (useful for inline extents where data follows the header).
func makeExtentBuf(sz int, gen, ramBytes uint64, comp uint8, extType uint8,
	diskBytenr, diskNumBytes, offset, numBytes uint64) []byte {
	if sz < fileExtentItemSize {
		sz = fileExtentItemSize
	}
	buf := make([]byte, sz)
	// generation at 0
	buf[0] = byte(gen)
	buf[1] = byte(gen >> 8)
	buf[2] = byte(gen >> 16)
	buf[3] = byte(gen >> 24)
	buf[4] = byte(gen >> 32)
	buf[5] = byte(gen >> 40)
	buf[6] = byte(gen >> 48)
	buf[7] = byte(gen >> 56)
	// ram_bytes at 8
	buf[8] = byte(ramBytes)
	buf[9] = byte(ramBytes >> 8)
	buf[10] = byte(ramBytes >> 16)
	buf[11] = byte(ramBytes >> 24)
	buf[12] = byte(ramBytes >> 32)
	buf[13] = byte(ramBytes >> 40)
	buf[14] = byte(ramBytes >> 48)
	buf[15] = byte(ramBytes >> 56)
	// compression at 16
	buf[16] = comp
	// encryption at 17
	buf[17] = 0
	// other_encoding at 18
	buf[18] = 0
	buf[19] = 0
	// type at 20
	buf[20] = extType
	// disk_bytenr at 21
	buf[21] = byte(diskBytenr)
	buf[22] = byte(diskBytenr >> 8)
	buf[23] = byte(diskBytenr >> 16)
	buf[24] = byte(diskBytenr >> 24)
	buf[25] = byte(diskBytenr >> 32)
	buf[26] = byte(diskBytenr >> 40)
	buf[27] = byte(diskBytenr >> 48)
	buf[28] = byte(diskBytenr >> 56)
	// disk_num_bytes at 29
	buf[29] = byte(diskNumBytes)
	buf[30] = byte(diskNumBytes >> 8)
	buf[31] = byte(diskNumBytes >> 16)
	buf[32] = byte(diskNumBytes >> 24)
	buf[33] = byte(diskNumBytes >> 32)
	buf[34] = byte(diskNumBytes >> 40)
	buf[35] = byte(diskNumBytes >> 48)
	buf[36] = byte(diskNumBytes >> 56)
	// offset at 37
	buf[37] = byte(offset)
	buf[38] = byte(offset >> 8)
	buf[39] = byte(offset >> 16)
	buf[40] = byte(offset >> 24)
	buf[41] = byte(offset >> 32)
	buf[42] = byte(offset >> 40)
	buf[43] = byte(offset >> 48)
	buf[44] = byte(offset >> 56)
	// num_bytes at 45
	buf[45] = byte(numBytes)
	buf[46] = byte(numBytes >> 8)
	buf[47] = byte(numBytes >> 16)
	buf[48] = byte(numBytes >> 24)
	buf[49] = byte(numBytes >> 32)
	buf[50] = byte(numBytes >> 40)
	buf[51] = byte(numBytes >> 48)
	buf[52] = byte(numBytes >> 56)
	return buf
}

func TestParseRegularExtent(t *testing.T) {
	// Regular extent: compression=none, disk_bytenr=0x100000, disk_num_bytes=4096
	buf := makeExtentBuf(fileExtentItemSize, 100, 4096, 0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 0, 4096)

	info, err := parseExtentItem(buf)
	if err != nil {
		t.Fatalf("parseExtentItem: %v", err)
	}

	if info.CompType != CompNone {
		t.Errorf("CompType = %v, want %v", info.CompType, CompNone)
	}
	if info.DiskBytes != 4096 {
		t.Errorf("DiskBytes = %d, want 4096", info.DiskBytes)
	}
	if info.RamBytes != 4096 {
		t.Errorf("RamBytes = %d, want 4096", info.RamBytes)
	}
	if info.RefBytes != 4096 {
		t.Errorf("RefBytes = %d, want 4096", info.RefBytes)
	}
	if info.DiskBytenr != 0x100000 {
		t.Errorf("DiskBytenr = 0x%x, want 0x100000", info.DiskBytenr)
	}
	if info.IsInline {
		t.Error("IsInline = true, want false")
	}
	if info.IsPrealloc {
		t.Error("IsPrealloc = true, want false")
	}
	if info.IsHole {
		t.Error("IsHole = true, want false")
	}
}

func TestParsePreallocExtent(t *testing.T) {
	buf := makeExtentBuf(fileExtentItemSize, 100, 8192, 0, BTRFS_FILE_EXTENT_PREALLOC, 0x200000, 8192, 0, 8192)

	info, err := parseExtentItem(buf)
	if err != nil {
		t.Fatalf("parseExtentItem: %v", err)
	}

	if !info.IsPrealloc {
		t.Error("IsPrealloc = false, want true")
	}
	if info.CompType != CompNone {
		t.Errorf("CompType = %v, want %v (prealloc uses comp from header)", info.CompType, CompNone)
	}
}

func TestParseHole(t *testing.T) {
	// Hole: disk_bytenr = 0
	buf := makeExtentBuf(fileExtentItemSize, 100, 4096, 0, BTRFS_FILE_EXTENT_REG, 0, 0, 0, 4096)

	info, err := parseExtentItem(buf)
	if err != nil {
		t.Fatalf("parseExtentItem: %v", err)
	}

	if !info.IsHole {
		t.Error("IsHole = false, want true")
	}
}

func TestParseInlineExtent(t *testing.T) {
	// Inline extent: type=INLINE, no disk_bytenr/offset/num_bytes fields.
	// The data starts right after the 21-byte header.
	inlineDataSize := 512
	hlen := fileExtentItemSize + inlineDataSize
	buf := makeExtentBuf(hlen, 100, 1024, 0, BTRFS_FILE_EXTENT_INLINE, 0, 0, 0, 0)

	info, err := parseExtentItem(buf)
	if err != nil {
		t.Fatalf("parseExtentItem: %v", err)
	}

	if !info.IsInline {
		t.Error("IsInline = false, want true")
	}
	if info.CompType != CompNone {
		t.Errorf("CompType = %v, want %v", info.CompType, CompNone)
	}
	// disk_num_bytes = hlen - inline_header_sz = hlen - 21
	expectedDiskBytes := uint64(hlen) - 21
	if info.DiskBytes != expectedDiskBytes {
		t.Errorf("DiskBytes = %d, want %d", info.DiskBytes, expectedDiskBytes)
	}
	if info.RamBytes != 1024 {
		t.Errorf("RamBytes = %d, want 1024", info.RamBytes)
	}
}

func TestParseInlineExtentCompressed(t *testing.T) {
	// Inline extent with lzo compression
	inlineDataSize := 512
	hlen := fileExtentItemSize + inlineDataSize
	buf := makeExtentBuf(hlen, 100, 2048, uint8(CompLzo), BTRFS_FILE_EXTENT_INLINE, 0, 0, 0, 0)

	info, err := parseExtentItem(buf)
	if err != nil {
		t.Fatalf("parseExtentItem: %v", err)
	}

	if info.CompType != CompLzo {
		t.Errorf("CompType = %v, want %v", info.CompType, CompLzo)
	}
}

func TestParseExtentItemShort(t *testing.T) {
	buf := make([]byte, 10)
	_, err := parseExtentItem(buf)
	if err == nil {
		t.Error("expected error for short buffer, got nil")
	}
}
