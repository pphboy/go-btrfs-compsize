package btrfscompsize

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Btrfs IOCTL magic and commands
const (
	BTRFS_IOCTL_MAGIC = 0x94

	// BTRFS_IOC_TREE_SEARCH_V2 corresponds to _IOWR(BTRFS_IOCTL_MAGIC, 17, btrfs_ioctl_search_args_v2).
	// The kernel's btrfs_ioctl_search_args_v2 has sizeof = 112 (key=104 + buf_size=8).
	// _IOC(3, 0x94, 17, 112) = 0xc0709411
	BTRFS_IOC_TREE_SEARCH_V2 = 0xc0709411
)

// Key types
const (
	BTRFS_EXTENT_DATA_KEY = 108
)

// File extent types
const (
	BTRFS_FILE_EXTENT_INLINE   = 0
	BTRFS_FILE_EXTENT_REG      = 1
	BTRFS_FILE_EXTENT_PREALLOC = 2
)

// SearchKey corresponds to kernel's struct btrfs_ioctl_search_key.
// Size: 104 bytes.
type SearchKey struct {
	TreeID      uint64 // offset 0
	MinObjectID uint64 // offset 8
	MaxObjectID uint64 // offset 16
	MinOffset   uint64 // offset 24
	MaxOffset   uint64 // offset 32
	MinTransID  uint64 // offset 40
	MaxTransID  uint64 // offset 48
	MinType     uint32 // offset 56
	MaxType     uint32 // offset 60
	NrItems     uint32 // offset 64, in/out
	Unused      uint32 // offset 68, align to 64 bits
	Unused1     uint64 // offset 72
	Unused2     uint64 // offset 80
	Unused3     uint64 // offset 88
	Unused4     uint64 // offset 96
}

// SearchHeader corresponds to kernel's struct btrfs_ioctl_search_header.
// Size: 32 bytes.
type SearchHeader struct {
	TransID  uint64 // offset 0
	ObjectID uint64 // offset 8
	Offset   uint64 // offset 16
	Type     uint32 // offset 24
	Len      uint32 // offset 28
}

// SearchArgsV2 is the userspace representation of btrfs_ioctl_search_args_v2.
// The kernel's struct uses a flexible array member (buf[]), but userspace
// provides a fixed 65536-byte buffer. Total size: 104 + 8 + 65536 = 65648 bytes.
type SearchArgsV2 struct {
	Key     SearchKey    // 104 bytes
	BufSize uint64       // 8 bytes
	Buf     [65536]byte  // search results buffer
}

// FileExtentItem corresponds to kernel's struct btrfs_file_extent_item.
// This is a packed struct (53 bytes). We parse fields manually from raw bytes
// because Go does not support packed structs natively.
type FileExtentItem struct {
	Generation    uint64
	RamBytes      uint64
	Compression   uint8
	Encryption    uint8
	OtherEncoding uint16
	Type          uint8
	DiskBytenr    uint64
	DiskNumBytes  uint64
	Offset        uint64
	NumBytes      uint64
}

const fileExtentItemSize = 53

// parseFileExtentItem parses a packed btrfs_file_extent_item from raw bytes.
// The buffer must be at least 53 bytes. Fields at unaligned offsets are read
// via unsafe.Pointer because the kernel struct uses __attribute__((__packed__)).
func parseFileExtentItem(buf []byte) (*FileExtentItem, error) {
	if len(buf) < fileExtentItemSize {
		return nil, fmt.Errorf("buffer too short for FileExtentItem: %d < %d", len(buf), fileExtentItemSize)
	}

	return &FileExtentItem{
		Generation:    *(*uint64)(unsafe.Pointer(&buf[0])),
		RamBytes:      *(*uint64)(unsafe.Pointer(&buf[8])),
		Compression:   buf[16],
		Encryption:    buf[17],
		OtherEncoding: *(*uint16)(unsafe.Pointer(&buf[18])),
		Type:          buf[20],
		DiskBytenr:    *(*uint64)(unsafe.Pointer(&buf[21])),
		DiskNumBytes:  *(*uint64)(unsafe.Pointer(&buf[29])),
		Offset:        *(*uint64)(unsafe.Pointer(&buf[37])),
		NumBytes:      *(*uint64)(unsafe.Pointer(&buf[45])),
	}, nil
}

// realIOCTL performs actual ioctl calls via unix.Syscall.
type realIOCTL struct {
	fd int
}

func (r *realIOCTL) treeSearchV2(args *SearchArgsV2) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL,
		uintptr(r.fd),
		uintptr(BTRFS_IOC_TREE_SEARCH_V2),
		uintptr(unsafe.Pointer(args)))
	if errno != 0 {
		return errno
	}
	return nil
}
