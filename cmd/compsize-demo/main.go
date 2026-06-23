package main

import (
	"fmt"
	"os"

	btrfs "github.com/pphboy/go-btrfs-compsize"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <path> [path...]\n", os.Args[0])
		os.Exit(1)
	}

	acc := btrfs.NewSummary()
	for _, path := range os.Args[1:] {
		if err := btrfs.Walk(path, acc, false); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
			os.Exit(1)
		}
	}

	printSummary(acc)
}

func printSummary(s *btrfs.Summary) {
	if s.Total.Uncomp == 0 {
		if s.NFiles == 0 {
			fmt.Fprintln(os.Stderr, "No files.")
		} else {
			fmt.Fprintln(os.Stderr, "All empty or still-delalloced files.")
		}
		os.Exit(1)
	}

	fmt.Printf("Processed %d file", s.NFiles)
	if s.NFiles > 1 {
		fmt.Printf("s")
	}
	fmt.Printf(", %d regular extents (%d refs), %d inline, %d fragments.\n",
		s.NExtents, s.NRefs, s.NInline, s.NFrag)

	fmt.Printf("%-10s %-8s %-12s %-12s %-12s\n",
		"Type", "Perc", "Disk Usage", "Uncompressed", "Referenced")

	totalPct := s.Total.Disk * 100 / s.Total.Uncomp
	fmt.Printf("%-10s %3d%%  %-12s %-12s %-12s\n",
		"TOTAL", totalPct,
		humanBytes(s.Total.Disk),
		humanBytes(s.Total.Uncomp),
		humanBytes(s.Total.Refd))

	for idx, stats := range s.ByType {
		name := btrfs.CompTypeName(idx)
		pct := stats.Disk * 100 / stats.Uncomp
		fmt.Printf("%-10s %3d%%  %-12s %-12s %-12s\n",
			name, pct,
			humanBytes(stats.Disk),
			humanBytes(stats.Uncomp),
			humanBytes(stats.Refd))
	}
}

func humanBytes(x uint64) string {
	units := "BKMGTPE"
	u := 0
	for x >= 10240 {
		u++
		x >>= 10
	}
	if x >= 1024 {
		return fmt.Sprintf("%d.%d%c", x>>10, x*10/1024%10, units[u+1])
	}
	return fmt.Sprintf("%d%c", x, units[u])
}
