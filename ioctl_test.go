package btrfscompsize

import (
	"testing"
	"unsafe"
)

func TestSearchKeySize(t *testing.T) {
	var sk SearchKey
	size := unsafe.Sizeof(sk)
	if size != 104 {
		t.Errorf("SearchKey size = %d, want 104", size)
	}
}

func TestSearchHeaderSize(t *testing.T) {
	var sh SearchHeader
	size := unsafe.Sizeof(sh)
	if size != 32 {
		t.Errorf("SearchHeader size = %d, want 32", size)
	}
}

func TestFileExtentItemSize(t *testing.T) {
	// The kernel's btrfs_file_extent_item is packed (53 bytes), but Go structs
	// are naturally aligned. The Go struct is 56 bytes due to padding after Type.
	// This is fine because parseFileExtentItem reads from raw bytes, not the struct layout.
	var fei FileExtentItem
	size := unsafe.Sizeof(fei)
	if size != 56 {
		t.Errorf("FileExtentItem size = %d, want 56 (Go-padded)", size)
	}
}

func TestSearchKeyFieldOffsets(t *testing.T) {
	var sk SearchKey
	base := uintptr(unsafe.Pointer(&sk))

	tests := []struct {
		name   string
		offset uintptr
		want   uintptr
	}{
		{"TreeID", uintptr(unsafe.Pointer(&sk.TreeID)) - base, 0},
		{"MinObjectID", uintptr(unsafe.Pointer(&sk.MinObjectID)) - base, 8},
		{"MaxObjectID", uintptr(unsafe.Pointer(&sk.MaxObjectID)) - base, 16},
		{"MinOffset", uintptr(unsafe.Pointer(&sk.MinOffset)) - base, 24},
		{"MaxOffset", uintptr(unsafe.Pointer(&sk.MaxOffset)) - base, 32},
		{"MinTransID", uintptr(unsafe.Pointer(&sk.MinTransID)) - base, 40},
		{"MaxTransID", uintptr(unsafe.Pointer(&sk.MaxTransID)) - base, 48},
		{"MinType", uintptr(unsafe.Pointer(&sk.MinType)) - base, 56},
		{"MaxType", uintptr(unsafe.Pointer(&sk.MaxType)) - base, 60},
		{"NrItems", uintptr(unsafe.Pointer(&sk.NrItems)) - base, 64},
		{"Unused", uintptr(unsafe.Pointer(&sk.Unused)) - base, 68},
		{"Unused1", uintptr(unsafe.Pointer(&sk.Unused1)) - base, 72},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.offset != tt.want {
				t.Errorf("SearchKey.%s offset = %d, want %d", tt.name, tt.offset, tt.want)
			}
		})
	}
}

func TestSearchHeaderFieldOffsets(t *testing.T) {
	var sh SearchHeader
	base := uintptr(unsafe.Pointer(&sh))

	tests := []struct {
		name   string
		offset uintptr
		want   uintptr
	}{
		{"TransID", uintptr(unsafe.Pointer(&sh.TransID)) - base, 0},
		{"ObjectID", uintptr(unsafe.Pointer(&sh.ObjectID)) - base, 8},
		{"Offset", uintptr(unsafe.Pointer(&sh.Offset)) - base, 16},
		{"Type", uintptr(unsafe.Pointer(&sh.Type)) - base, 24},
		{"Len", uintptr(unsafe.Pointer(&sh.Len)) - base, 28},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.offset != tt.want {
				t.Errorf("SearchHeader.%s offset = %d, want %d", tt.name, tt.offset, tt.want)
			}
		})
	}
}


func TestConstants(t *testing.T) {
	if BTRFS_IOC_TREE_SEARCH_V2 != 0xc0709411 {
		t.Errorf("BTRFS_IOC_TREE_SEARCH_V2 = 0x%x, want 0xc0709411", BTRFS_IOC_TREE_SEARCH_V2)
	}
	if BTRFS_EXTENT_DATA_KEY != 108 {
		t.Errorf("BTRFS_EXTENT_DATA_KEY = %d, want 108", BTRFS_EXTENT_DATA_KEY)
	}
	if BTRFS_FILE_EXTENT_INLINE != 0 {
		t.Errorf("BTRFS_FILE_EXTENT_INLINE = %d, want 0", BTRFS_FILE_EXTENT_INLINE)
	}
	if BTRFS_FILE_EXTENT_REG != 1 {
		t.Errorf("BTRFS_FILE_EXTENT_REG = %d, want 1", BTRFS_FILE_EXTENT_REG)
	}
	if BTRFS_FILE_EXTENT_PREALLOC != 2 {
		t.Errorf("BTRFS_FILE_EXTENT_PREALLOC = %d, want 2", BTRFS_FILE_EXTENT_PREALLOC)
	}
}

func TestParseFileExtentItem(t *testing.T) {
	// Construct a minimal valid buffer for a regular (non-inline) extent.
	// Layout: generation(8) + ram_bytes(8) + compression(1) + encryption(1) +
	//         other_encoding(2) + type(1) + disk_bytenr(8) + disk_num_bytes(8) +
	//         offset(8) + num_bytes(8) = 53 bytes
	buf := make([]byte, fileExtentItemSize)

	// generation = 100 at offset 0
	buf[0] = 100
	// ram_bytes = 4096 at offset 8
	buf[8] = 0x10 // 4096 = 0x1000
	buf[9] = 0x10 // little-endian: 0x00001000 -> bytes: 0x00, 0x10, 0x00, 0x00
	// Actually let me just set ram_bytes = 4096 properly
	buf[8] = 0x00
	buf[9] = 0x10
	buf[10] = 0x00
	buf[11] = 0x00
	buf[12] = 0x00
	buf[13] = 0x00
	buf[14] = 0x00
	buf[15] = 0x00
	// compression = 0 (none) at offset 16
	buf[16] = 0
	// type = BTRFS_FILE_EXTENT_REG (1) at offset 20
	buf[20] = BTRFS_FILE_EXTENT_REG
	// disk_bytenr = 0x100000 at offset 21 (1MB)
	buf[21] = 0x00
	buf[22] = 0x00
	buf[23] = 0x10
	buf[24] = 0x00
	buf[25] = 0x00
	buf[26] = 0x00
	buf[27] = 0x00
	buf[28] = 0x00
	// disk_num_bytes = 4096 at offset 29
	buf[29] = 0x00
	buf[30] = 0x10
	buf[31] = 0x00
	buf[32] = 0x00
	buf[33] = 0x00
	buf[34] = 0x00
	buf[35] = 0x00
	buf[36] = 0x00
	// num_bytes = 4096 at offset 45
	buf[45] = 0x00
	buf[46] = 0x10
	buf[47] = 0x00
	buf[48] = 0x00
	buf[49] = 0x00
	buf[50] = 0x00
	buf[51] = 0x00
	buf[52] = 0x00

	fei, err := parseFileExtentItem(buf)
	if err != nil {
		t.Fatalf("parseFileExtentItem: %v", err)
	}

	if fei.Compression != 0 {
		t.Errorf("Compression = %d, want 0", fei.Compression)
	}
	if fei.Type != BTRFS_FILE_EXTENT_REG {
		t.Errorf("Type = %d, want %d", fei.Type, BTRFS_FILE_EXTENT_REG)
	}
	if fei.DiskBytenr != 0x100000 {
		t.Errorf("DiskBytenr = 0x%x, want 0x100000", fei.DiskBytenr)
	}
	if fei.DiskNumBytes != 4096 {
		t.Errorf("DiskNumBytes = %d, want 4096", fei.DiskNumBytes)
	}
}

func TestParseFileExtentItemShort(t *testing.T) {
	buf := make([]byte, 10)
	_, err := parseFileExtentItem(buf)
	if err == nil {
		t.Error("expected error for short buffer, got nil")
	}
}
