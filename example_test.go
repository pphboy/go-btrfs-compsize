package btrfscompsize_test

import (
	"fmt"
	"log"

	btrfs "github.com/pphboy/go-btrfs-compsize"
)

func ExampleQuery() {
	summary, err := btrfs.Query("/path/to/btrfs/dir")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Files: %d\n", summary.NFiles)
	for idx, stats := range summary.ByType {
		name := btrfs.CompTypeName(idx)
		pct := stats.Disk * 100 / stats.Uncomp
		fmt.Printf("  %-10s %3d%%  disk=%d uncomp=%d refd=%d\n",
			name, pct, stats.Disk, stats.Uncomp, stats.Refd)
	}
}

func ExampleWalk() {
	acc := btrfs.NewSummary()
	err := btrfs.Walk("/path/to/btrfs/dir", acc, true)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Files: %d, Extents: %d, Fragments: %d\n",
		acc.NFiles, acc.NExtents, acc.NFrag)
}
