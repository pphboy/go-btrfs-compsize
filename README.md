# go-btrfs-compsize

Go library for querying btrfs file compression statistics via IOCTL.

Inspired by [compsize](https://github.com/kilobyte/compsize), this library provides a clean Go API for querying btrfs extent information and compression ratios.

## Install

```bash
go get github.com/pphboy/go-btrfs-compsize
```

## Usage

```go
package main

import (
    "fmt"
    "log"

    btrfs "github.com/pphboy/go-btrfs-compsize"
)

func main() {
    summary, err := btrfs.Query("/path/to/btrfs/dir")
    if err != nil {
        log.Fatal(err)
    }

    fmt.Printf("Files: %d\n", summary.NFiles)
    for ct, stats := range summary.ByType {
        pct := stats.Disk * 100 / stats.Uncomp
        fmt.Printf("  %-10s %3d%%  disk=%d uncomp=%d refd=%d\n",
            ct, pct, stats.Disk, stats.Uncomp, stats.Refd)
    }
}
```

## API

### `Query(path string) (*Summary, error)`

Query compression statistics for a file or directory (recursive).

### `QueryFileStats(path string) (*FileStats, error)`

Query extent information for a single file.

### `Walk(path string, acc *Summary, oneFS bool) error`

Walk directory tree, accumulating stats into `acc`. Set `oneFS` to true to skip crossing filesystem boundaries.

## Build & Test

```bash
make test    # run tests
make lint    # run linter
make cover   # generate coverage report
```

## License

MIT
