package btrfscompsize

import "testing"

func TestCompTypeString(t *testing.T) {
	tests := []struct {
		ct   CompType
		want string
	}{
		{CompNone, "none"},
		{CompZlib, "zlib"},
		{CompLzo, "lzo"},
		{CompZstd, "zstd"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := tt.ct.String()
			if got != tt.want {
				t.Errorf("CompType(%d).String() = %q, want %q", tt.ct, got, tt.want)
			}
		})
	}
}

func TestCompTypeUnknown(t *testing.T) {
	ct := CompType(42)
	got := ct.String()
	want := "?42"
	if got != want {
		t.Errorf("CompType(42).String() = %q, want %q", got, want)
	}
}

func TestCompIndex(t *testing.T) {
	tests := []struct {
		name      string
		compType  uint8
		isPrealloc bool
		want      int
	}{
		{"none", 0, false, 0},
		{"zlib", 1, false, 1},
		{"lzo", 2, false, 2},
		{"zstd", 3, false, 3},
		{"prealloc", 0, true, 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compIndex(tt.compType, tt.isPrealloc)
			if got != tt.want {
				t.Errorf("compIndex(%d, %v) = %d, want %d", tt.compType, tt.isPrealloc, got, tt.want)
			}
		})
	}
}

func TestCompIndexName(t *testing.T) {
	tests := []struct {
		idx  int
		want string
	}{
		{0, "none"},
		{1, "zlib"},
		{2, "lzo"},
		{3, "zstd"},
		{256, "prealloc"},
		{42, "?42"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := compIndexName(tt.idx)
			if got != tt.want {
				t.Errorf("compIndexName(%d) = %q, want %q", tt.idx, got, tt.want)
			}
		})
	}
}
