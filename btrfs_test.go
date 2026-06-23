package btrfscompsize

import (
	"encoding/binary"
	"errors"
	"testing"
)

// mockIOCTL implements ioctler for testing.
type mockIOCTL struct {
	responses []mockResponse
	callCount int
}

type mockResponse struct {
	nrItems uint32
	items   []mockItem
}

type mockItem struct {
	transID  uint64
	objectID uint64
	offset   uint64
	itemType uint32
	data     []byte
}

func (m *mockIOCTL) treeSearchV2(args *SearchArgsV2) error {
	if m.callCount >= len(m.responses) {
		args.Key.NrItems = 0
		return nil
	}
	resp := m.responses[m.callCount]
	m.callCount++

	args.Key.NrItems = resp.nrItems

	pos := 0
	for _, item := range resp.items {
		binary.LittleEndian.PutUint64(args.Buf[pos:], item.transID)
		binary.LittleEndian.PutUint64(args.Buf[pos+8:], item.objectID)
		binary.LittleEndian.PutUint64(args.Buf[pos+16:], item.offset)
		binary.LittleEndian.PutUint32(args.Buf[pos+24:], item.itemType)
		binary.LittleEndian.PutUint32(args.Buf[pos+28:], uint32(len(item.data)))
		pos += 32
		copy(args.Buf[pos:], item.data)
		pos += len(item.data)
	}

	return nil
}

func makeExtentData(compType uint8, extType uint8, diskBytenr, diskNumBytes, ramBytes, numBytes uint64) []byte {
	buf := make([]byte, fileExtentItemSize)
	buf[0] = 1
	binary.LittleEndian.PutUint64(buf[8:], ramBytes)
	buf[16] = compType
	buf[20] = extType
	binary.LittleEndian.PutUint64(buf[21:], diskBytenr)
	binary.LittleEndian.PutUint64(buf[29:], diskNumBytes)
	binary.LittleEndian.PutUint64(buf[45:], numBytes)
	return buf
}

func TestSearchFileSingleExtent(t *testing.T) {
	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
			}},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.nExts != 1 {
		t.Errorf("nExts = %d, want 1", stats.nExts)
	}
	if stats.disk[CompNone] != 4096 {
		t.Errorf("disk[none] = %d, want 4096", stats.disk[CompNone])
	}
	if stats.uncomp[CompNone] != 4096 {
		t.Errorf("uncomp[none] = %d, want 4096", stats.uncomp[CompNone])
	}
	if stats.refd[CompNone] != 4096 {
		t.Errorf("refd[none] = %d, want 4096", stats.refd[CompNone])
	}
}

func TestSearchFileMultipleExtents(t *testing.T) {
	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 3, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
				{transID: 100, objectID: 256, offset: 4096, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(2, BTRFS_FILE_EXTENT_REG, 0x200000, 2048, 4096, 4096)},
				{transID: 100, objectID: 256, offset: 8192, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(2, BTRFS_FILE_EXTENT_REG, 0x300000, 2048, 4096, 4096)},
			}},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.nExts != 3 {
		t.Errorf("nExts = %d, want 3", stats.nExts)
	}
	if stats.disk[CompNone] != 4096 {
		t.Errorf("disk[none] = %d, want 4096", stats.disk[CompNone])
	}
	if stats.disk[CompLzo] != 4096 {
		t.Errorf("disk[lzo] = %d, want 4096", stats.disk[CompLzo])
	}
	if stats.uncomp[CompLzo] != 8192 {
		t.Errorf("uncomp[lzo] = %d, want 8192", stats.uncomp[CompLzo])
	}
}

func TestSearchFileInlineExtent(t *testing.T) {
	inlineData := make([]byte, 512)
	inlineItemData := make([]byte, fileExtentItemSize+512)
	copy(inlineItemData, makeExtentData(0, BTRFS_FILE_EXTENT_INLINE, 0, 0, 1024, 0))
	copy(inlineItemData[fileExtentItemSize:], inlineData)

	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: inlineItemData},
			}},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.nInln != 1 {
		t.Errorf("nInln = %d, want 1", stats.nInln)
	}
	expectedDisk := uint64(fileExtentItemSize+512) - uint64(inlineHeaderSize)
	if stats.disk[CompNone] != expectedDisk {
		t.Errorf("disk[none] = %d, want %d", stats.disk[CompNone], expectedDisk)
	}
	if stats.uncomp[CompNone] != 1024 {
		t.Errorf("uncomp[none] = %d, want 1024", stats.uncomp[CompNone])
	}
}

func TestSearchFileReflinkDedup(t *testing.T) {
	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 2, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
				{transID: 100, objectID: 256, offset: 4096, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
			}},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.disk[CompNone] != 4096 {
		t.Errorf("disk[none] = %d, want 4096 (deduped)", stats.disk[CompNone])
	}
	if stats.refd[CompNone] != 8192 {
		t.Errorf("refd[none] = %d, want 8192", stats.refd[CompNone])
	}
	if stats.nRefs != 2 {
		t.Errorf("nRefs = %d, want 2", stats.nRefs)
	}
}

func TestSearchFileHole(t *testing.T) {
	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0, 0, 4096, 4096)},
			}},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.nExts != 0 {
		t.Errorf("nExts = %d, want 0 (hole)", stats.nExts)
	}
	if stats.disk[CompNone] != 0 {
		t.Errorf("disk[none] = %d, want 0 (hole)", stats.disk[CompNone])
	}
}

func TestSearchFilePrealloc(t *testing.T) {
	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_PREALLOC, 0x100000, 8192, 8192, 8192)},
			}},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.nExts != 1 {
		t.Errorf("nExts = %d, want 1", stats.nExts)
	}
	if stats.disk[compPreallocIdx] != 8192 {
		t.Errorf("disk[prealloc] = %d, want 8192", stats.disk[compPreallocIdx])
	}
}

func TestSearchFileBufferRetry(t *testing.T) {
	items1 := make([]mockItem, 513)
	for i := range items1 {
		items1[i] = mockItem{
			transID: 100, objectID: 256, offset: uint64(i * 4096),
			itemType: BTRFS_EXTENT_DATA_KEY,
			data:     makeExtentData(0, BTRFS_FILE_EXTENT_REG, uint64(0x100000+i*0x1000), 4096, 4096, 4096),
		}
	}
	items2 := []mockItem{
		{transID: 100, objectID: 256, offset: 513 * 4096, itemType: BTRFS_EXTENT_DATA_KEY,
			data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0xF00000, 4096, 4096, 4096)},
	}

	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 513, items: items1},
			{nrItems: 1, items: items2},
		},
	}

	seen := make(map[uint64]struct{})
	stats, err := searchFile(mock, 256, seen)
	if err != nil {
		t.Fatalf("searchFile: %v", err)
	}

	if stats.nExts != 514 {
		t.Errorf("nExts = %d, want 514", stats.nExts)
	}
	if mock.callCount != 2 {
		t.Errorf("callCount = %d, want 2 (retried)", mock.callCount)
	}
}

func TestSearchFileIOCTLError(t *testing.T) {
	mock := &mockIOCTLErr{err: errors.New("ENOTTY")}
	_, err := searchFile(mock, 256, make(map[uint64]struct{}))
	if err == nil {
		t.Error("expected error, got nil")
	}
}

type mockIOCTLErr struct {
	err error
}

func (m *mockIOCTLErr) treeSearchV2(args *SearchArgsV2) error {
	return m.err
}

func TestSearchFileGlobalDedup(t *testing.T) {
	// Two files sharing the same seen map, with the same disk_bytenr (reflink)
	sharedSeen := make(map[uint64]struct{})

	mock1 := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
			}},
		},
	}
	s1, err := searchFile(mock1, 256, sharedSeen)
	if err != nil {
		t.Fatalf("searchFile 1: %v", err)
	}

	mock2 := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 257, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
			}},
		},
	}
	s2, err := searchFile(mock2, 257, sharedSeen)
	if err != nil {
		t.Fatalf("searchFile 2: %v", err)
	}

	// First file counts the extent
	if s1.nExts != 1 {
		t.Errorf("file1 nExts = %d, want 1", s1.nExts)
	}
	// Second file should NOT count it again (global dedup)
	if s2.nExts != 0 {
		t.Errorf("file2 nExts = %d, want 0 (global dedup)", s2.nExts)
	}
	// But refd should count for both
	if s1.refd[CompNone] != 4096 {
		t.Errorf("file1 refd = %d, want 4096", s1.refd[CompNone])
	}
	if s2.refd[CompNone] != 4096 {
		t.Errorf("file2 refd = %d, want 4096", s2.refd[CompNone])
	}
}
