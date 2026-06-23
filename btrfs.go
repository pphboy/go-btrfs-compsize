package btrfscompsize

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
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
	fragEnd  uint64              // per-file fragmentation tracking (reset per file)
}

// NewSummary creates an initialized Summary.
func NewSummary() *Summary {
	return &Summary{
		ByType: make(map[int]CompStats),
		seen:   make(map[uint64]struct{}, 1024),
	}
}

// ioctler abstracts the btrfs IOCTL call for testability.
type ioctler interface {
	treeSearchV2(args *SearchArgsV2) error
}

// Pool for SearchArgsV2 to avoid 65KB per-file heap allocations.
var searchArgsPool = sync.Pool{
	New: func() any {
		return &SearchArgsV2{BufSize: 65536}
	},
}

// searchFileInto queries extent information for a single inode and accumulates
// results directly into acc. This avoids per-file fileStats allocations.
func searchFileInto(ictl ioctler, ino uint64, acc *Summary) error {
	args := searchArgsPool.Get().(*SearchArgsV2)
	defer searchArgsPool.Put(args)

	args.Key = SearchKey{
		MinObjectID: ino,
		MaxObjectID: ino,
		MinOffset:   0,
		MaxOffset:   ^uint64(0),
		MinTransID:  0,
		MaxTransID:  ^uint64(0),
		MinType:     BTRFS_EXTENT_DATA_KEY,
		MaxType:     BTRFS_EXTENT_DATA_KEY,
		NrItems:     ^uint32(0),
	}

	acc.fragEnd = ^uint64(0)

	for {
		if err := ictl.treeSearchV2(args); err != nil {
			return fmt.Errorf("TREE_SEARCH_V2: %w", err)
		}

		nrItems := args.Key.NrItems
		if nrItems == 0 {
			break
		}

		bp := args.Buf[:]
		var lastOffset uint64
		for i := uint32(0); i < nrItems; i++ {
			if len(bp) < 32 {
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

			if err := processExtent(itemData, acc); err != nil {
				return fmt.Errorf("process extent: %w", err)
			}
		}

		if args.Key.NrItems > 512 {
			args.Key.NrItems = ^uint32(0)
			args.Key.MinOffset = lastOffset + 1
			continue
		}
		break
	}

	return nil
}

func processExtent(data []byte, acc *Summary) error {
	info, err := parseExtentItem(data)
	if err != nil {
		return err
	}

	if info.IsHole {
		return nil
	}

	if info.IsInline {
		idx := int(info.CompType)
		cs := acc.ByType[idx]
		cs.Disk += info.DiskBytes
		cs.Uncomp += info.RamBytes
		cs.Refd += info.RamBytes
		acc.ByType[idx] = cs

		acc.Total.Disk += info.DiskBytes
		acc.Total.Uncomp += info.RamBytes
		acc.Total.Refd += info.RamBytes

		acc.NInline++
		acc.NFrag++
		acc.fragEnd = ^uint64(0)
		return nil
	}

	var idx int
	if info.IsPrealloc {
		idx = compPreallocIdx
	} else {
		idx = int(info.CompType)
	}

	pageno := info.DiskBytenr >> 12
	if _, exists := acc.seen[pageno]; !exists {
		acc.seen[pageno] = struct{}{}

		cs := acc.ByType[idx]
		cs.Disk += info.DiskBytes
		cs.Uncomp += info.RamBytes
		acc.ByType[idx] = cs

		acc.Total.Disk += info.DiskBytes
		acc.Total.Uncomp += info.RamBytes

		acc.NExtents++
	}

	cs := acc.ByType[idx]
	cs.Refd += info.RefBytes
	acc.ByType[idx] = cs
	acc.Total.Refd += info.RefBytes
	acc.NRefs++

	if info.DiskBytenr != acc.fragEnd {
		acc.NFrag++
	}
	acc.fragEnd = info.DiskBytenr + info.DiskBytes

	return nil
}

// Query queries compression statistics for a file or directory (recursive).
func Query(path string) (*Summary, error) {
	acc := NewSummary()
	if err := walkPath(path, acc, false); err != nil {
		return nil, err
	}
	return acc, nil
}

// Walk walks the directory tree rooted at path, accumulating stats into acc.
func Walk(path string, acc *Summary, oneFS bool) error {
	return walkPath(path, acc, oneFS)
}

func walkPath(root string, acc *Summary, oneFS bool) error {
	var rootDev uint64
	first := true

	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsPermission(err) {
				fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
				return nil
			}
			return err
		}

		// Skip non-regular, non-directory entries (symlinks, devices, etc.)
		t := d.Type()
		if t&os.ModeSymlink != 0 || t&os.ModeDevice != 0 || t&os.ModeNamedPipe != 0 || t&os.ModeSocket != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if !d.IsDir() {
			// Need Stat for inode and dev
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			sys := fi.Sys().(*syscall.Stat_t)

			if first {
				rootDev = sys.Dev
				first = false
			}

			if oneFS && sys.Dev != rootDev {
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
			if err := searchFileInto(ictl, sys.Ino, acc); err != nil {
				return fmt.Errorf("search %s: %w", path, err)
			}
			acc.NFiles++
		}

		return nil
	})
}
