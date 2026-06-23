package btrfscompsize

import "fmt"

// CompType represents a btrfs compression algorithm.
// Values correspond to the kernel's btrfs_file_extent_item.compression field (uint8).
type CompType uint8

const (
	CompNone CompType = 0
	CompZlib CompType = 1
	CompLzo  CompType = 2
	CompZstd CompType = 3
)

// Special extent type tokens used as array indices for statistics.
// These are not real compression types from the kernel.
const (
	compPreallocIdx = 256 // BTRFS_FILE_EXTENT_PREALLOC mapped to this index
	maxEntries      = 257 // 256 compression types + 1 for prealloc
)

var compNames = map[CompType]string{
	CompNone: "none",
	CompZlib: "zlib",
	CompLzo:  "lzo",
	CompZstd: "zstd",
}

// String returns the human-readable name of the compression type.
// Unknown types are displayed as "?N".
func (c CompType) String() string {
	if name, ok := compNames[c]; ok {
		return name
	}
	return fmt.Sprintf("?%d", c)
}

// compIndex maps an extent to its statistics array index.
// Regular extents use their compression type as index.
// Prealloc extents use compPreallocIdx.
func compIndex(compType uint8, isPrealloc bool) int {
	if isPrealloc {
		return compPreallocIdx
	}
	return int(compType)
}

// compIndexName returns the display name for a statistics array index.
func compIndexName(idx int) string {
	if idx == compPreallocIdx {
		return "prealloc"
	}
	ct := CompType(idx)
	return ct.String()
}

// CompTypeName returns the display name for a statistics map key.
// This is the public version of compIndexName.
func CompTypeName(idx int) string {
	return compIndexName(idx)
}
