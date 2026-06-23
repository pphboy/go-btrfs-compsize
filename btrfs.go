package btrfscompsize

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// CompStats holds per-compression-type aggregated statistics.
type CompStats struct {
	Disk   uint64
	Uncomp uint64
	Refd   uint64
}

// Summary holds the aggregated compression statistics for a set of files.
type Summary struct {
	NFiles   uint64
	NExtents uint64
	NRefs    uint64
	NInline  uint64
	NFrag    uint64
	ByType   map[int]CompStats // key is CompType or compPreallocIdx
	Total    CompStats
	seen     map[uint64]struct{} // global extent dedup
}

// NewSummary creates an initialized Summary.
func NewSummary() *Summary {
	return &Summary{
		ByType: make(map[int]CompStats),
		seen:   make(map[uint64]struct{}, 1024),
	}
}

// fileStats holds per-file statistics during processing.
type fileStats struct {
	disk    [maxEntries]uint64
	uncomp  [maxEntries]uint64
	refd    [maxEntries]uint64
	nFiles  uint64
	nExts   uint64
	nRefs   uint64
	nInln   uint64
	nFrag   uint64
	fragEnd uint64
}

// ioctler abstracts the btrfs IOCTL call for testability.
type ioctler interface {
	treeSearchV2(args *SearchArgsV2) error
}

// searchFile queries extent information for a single inode via TREE_SEARCH_V2.
// seen is a shared map for global extent deduplication across files.
func searchFile(ictl ioctler, ino uint64, seen map[uint64]struct{}) (*fileStats, error) {
	ws := &fileStats{
		fragEnd: ^uint64(0), // max uint64
	}

	args := &SearchArgsV2{
		Key: SearchKey{
			MinObjectID: ino,
			MaxObjectID: ino,
			MinOffset:   0,
			MaxOffset:   ^uint64(0),
			MinTransID:  0,
			MaxTransID:  ^uint64(0),
			MinType:     BTRFS_EXTENT_DATA_KEY,
			MaxType:     BTRFS_EXTENT_DATA_KEY,
			NrItems:     ^uint32(0),
		},
		BufSize: 65536,
	}

	for {
		if err := ictl.treeSearchV2(args); err != nil {
			return nil, fmt.Errorf("TREE_SEARCH_V2: %w", err)
		}

		nrItems := args.Key.NrItems
		if nrItems == 0 {
			break
		}

		bp := args.Buf[:]
		var lastOffset uint64
		for i := uint32(0); i < nrItems; i++ {
			if len(bp) < 32 { // SearchHeader size
				break
			}
			head := SearchHeader{
				TransID:  binary.LittleEndian.Uint64(bp[0:]),
				ObjectID: binary.LittleEndian.Uint64(bp[8:]),
				Offset:   binary.LittleEndian.Uint64(bp[16:]),
				Type:     binary.LittleEndian.Uint32(bp[24:]),
				Len:      binary.LittleEndian.Uint32(bp[28:]),
			}
			lastOffset = head.Offset
			bp = bp[32:]

			if int(head.Len) > len(bp) {
				break
			}
			itemData := bp[:head.Len]
			bp = bp[head.Len:]

			if err := processExtent(itemData, ws, seen); err != nil {
				return nil, fmt.Errorf("process extent: %w", err)
			}
		}

		// Retry if buffer was full (>512 items suggests potential overflow)
		if args.Key.NrItems > 512 {
			args.Key.NrItems = ^uint32(0)
			args.Key.MinOffset = lastOffset + 1
			continue
		}
		break
	}

	return ws, nil
}

func processExtent(data []byte, ws *fileStats, seen map[uint64]struct{}) error {
	info, err := parseExtentItem(data)
	if err != nil {
		return err
	}

	if info.IsHole {
		return nil
	}

	if info.IsInline {
		idx := int(info.CompType)
		ws.disk[idx] += info.DiskBytes
		ws.uncomp[idx] += info.RamBytes
		ws.refd[idx] += info.RamBytes
		ws.nInln++
		ws.nFrag++
		ws.fragEnd = ^uint64(0)
		return nil
	}

	var idx int
	if info.IsPrealloc {
		idx = compPreallocIdx
	} else {
		idx = int(info.CompType)
	}

	// Dedup: count disk bytes only once per unique extent
	pageno := info.DiskBytenr >> 12
	if _, exists := seen[pageno]; !exists {
		seen[pageno] = struct{}{}
		ws.disk[idx] += info.DiskBytes
		ws.uncomp[idx] += info.RamBytes
		ws.nExts++
	}
	ws.refd[idx] += info.RefBytes
	ws.nRefs++

	// Fragmentation: count contiguous extent runs
	if info.DiskBytenr != ws.fragEnd {
		ws.nFrag++
	}
	ws.fragEnd = info.DiskBytenr + info.DiskBytes

	return nil
}

// Query queries compression statistics for a file or directory (recursive).
// Equivalent to compsize <path>.
func Query(path string) (*Summary, error) {
	acc := NewSummary()
	if err := walkPath(path, acc, false, nil); err != nil {
		return nil, err
	}
	return acc, nil
}

// Walk walks the directory tree rooted at path, accumulating stats into acc.
// If oneFS is true, it does not cross filesystem boundaries.
func Walk(path string, acc *Summary, oneFS bool) error {
	return walkPath(path, acc, oneFS, nil)
}

func walkPath(path string, acc *Summary, oneFS bool, rootDev *uint64) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}

	// Skip special files
	mode := fi.Mode()
	if mode&os.ModeSymlink != 0 || mode&os.ModeDevice != 0 || mode&os.ModeNamedPipe != 0 || mode&os.ModeSocket != 0 {
		return nil
	}

	sys := fi.Sys().(*syscall.Stat_t)

	if oneFS && rootDev != nil && sys.Dev != *rootDev {
		return nil
	}

	if fi.IsDir() {
		dev := sys.Dev
		entries, err := os.ReadDir(path)
		if err != nil {
			return fmt.Errorf("readdir %s: %w", path, err)
		}
		for _, entry := range entries {
			if entry.Name() == "." || entry.Name() == ".." {
				continue
			}
			childPath := filepath.Join(path, entry.Name())
			if err := walkPath(childPath, acc, oneFS, &dev); err != nil {
				if os.IsPermission(err) {
					fmt.Fprintf(os.Stderr, "%s: %v\n", childPath, err)
					continue
				}
				return err
			}
		}
		return nil
	}

	if !fi.Mode().IsRegular() {
		return nil
	}

	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENXIO) || errors.Is(err, unix.ENODEV) || errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer unix.Close(fd)

	ictl := &realIOCTL{fd: fd}
	ws, err := searchFile(ictl, sys.Ino, acc.seen)
	if err != nil {
		return fmt.Errorf("search %s: %w", path, err)
	}

	acc.NFiles++
	acc.NExtents += ws.nExts
	acc.NRefs += ws.nRefs
	acc.NInline += ws.nInln
	acc.NFrag += ws.nFrag

	for i := 0; i < maxEntries; i++ {
		if ws.uncomp[i] == 0 && ws.refd[i] == 0 {
			continue
		}
		cs := acc.ByType[i]
		cs.Disk += ws.disk[i]
		cs.Uncomp += ws.uncomp[i]
		cs.Refd += ws.refd[i]
		acc.ByType[i] = cs

		acc.Total.Disk += ws.disk[i]
		acc.Total.Uncomp += ws.uncomp[i]
		acc.Total.Refd += ws.refd[i]
	}

	return nil
}
