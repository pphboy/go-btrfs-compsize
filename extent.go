package btrfscompsize

import "fmt"

// Inline extent header size: sizeof(btrfs_file_extent_item) - disk_bytenr(8) - disk_num_bytes(8) - offset(8) - num_bytes(8)
// = 53 - 32 = 21
const inlineHeaderSize = 21

// ExtentInfo holds parsed information about a single btrfs extent.
type ExtentInfo struct {
	CompType   CompType
	DiskBytes  uint64 // bytes on disk
	RamBytes   uint64 // uncompressed size
	RefBytes   uint64 // referenced (apparent) size
	DiskBytenr uint64 // physical offset on disk
	IsInline   bool
	IsPrealloc bool
	IsHole     bool
}

// parseExtentItem parses a btrfs_file_extent_item from raw bytes.
// The buffer must contain at least the file_extent_item header.
// For inline extents, buf should include the inline data (total = header + data).
func parseExtentItem(buf []byte) (*ExtentInfo, error) {
	if len(buf) < fileExtentItemSize {
		return nil, fmt.Errorf("buffer too short for extent item: %d < %d", len(buf), fileExtentItemSize)
	}

	fei, err := parseFileExtentItem(buf)
	if err != nil {
		return nil, err
	}

	// Inline extent
	if fei.Type == BTRFS_FILE_EXTENT_INLINE {
		hlen := len(buf)
		inlineHeaderSz := inlineHeaderSize
		if hlen <= inlineHeaderSz {
			return nil, fmt.Errorf("inline extent header too small: %d <= %d", hlen, inlineHeaderSz)
		}
		diskNumBytes := uint64(hlen) - uint64(inlineHeaderSz)
		return &ExtentInfo{
			CompType:  CompType(fei.Compression),
			DiskBytes: diskNumBytes,
			RamBytes:  fei.RamBytes,
			RefBytes:  fei.RamBytes,
			IsInline:  true,
		}, nil
	}

	// Prealloc extent
	isPrealloc := fei.Type == BTRFS_FILE_EXTENT_PREALLOC

	// Hole: disk_bytenr == 0
	if fei.DiskBytenr == 0 {
		return &ExtentInfo{
			IsHole: true,
		}, nil
	}

	// Regular or prealloc extent
	return &ExtentInfo{
		CompType:   CompType(fei.Compression),
		DiskBytes:  fei.DiskNumBytes,
		RamBytes:   fei.RamBytes,
		RefBytes:   fei.NumBytes,
		DiskBytenr: fei.DiskBytenr,
		IsPrealloc: isPrealloc,
	}, nil
}
