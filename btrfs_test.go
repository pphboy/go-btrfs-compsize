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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.NExtents != 1 {
		t.Errorf("NExtents = %d, want 1", acc.NExtents)
	}
	cs := acc.ByType[int(CompNone)]
	if cs.Disk != 4096 {
		t.Errorf("Disk[none] = %d, want 4096", cs.Disk)
	}
	if cs.Uncomp != 4096 {
		t.Errorf("Uncomp[none] = %d, want 4096", cs.Uncomp)
	}
	if cs.Refd != 4096 {
		t.Errorf("Refd[none] = %d, want 4096", cs.Refd)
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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.NExtents != 3 {
		t.Errorf("NExtents = %d, want 3", acc.NExtents)
	}
	if acc.ByType[int(CompNone)].Disk != 4096 {
		t.Errorf("Disk[none] = %d, want 4096", acc.ByType[int(CompNone)].Disk)
	}
	if acc.ByType[int(CompLzo)].Disk != 4096 {
		t.Errorf("Disk[lzo] = %d, want 4096", acc.ByType[int(CompLzo)].Disk)
	}
	if acc.ByType[int(CompLzo)].Uncomp != 8192 {
		t.Errorf("Uncomp[lzo] = %d, want 8192", acc.ByType[int(CompLzo)].Uncomp)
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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.NInline != 1 {
		t.Errorf("NInline = %d, want 1", acc.NInline)
	}
	expectedDisk := uint64(fileExtentItemSize+512) - uint64(inlineHeaderSize)
	if acc.ByType[int(CompNone)].Disk != expectedDisk {
		t.Errorf("Disk[none] = %d, want %d", acc.ByType[int(CompNone)].Disk, expectedDisk)
	}
	if acc.ByType[int(CompNone)].Uncomp != 1024 {
		t.Errorf("Uncomp[none] = %d, want 1024", acc.ByType[int(CompNone)].Uncomp)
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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.ByType[int(CompNone)].Disk != 4096 {
		t.Errorf("Disk[none] = %d, want 4096 (deduped)", acc.ByType[int(CompNone)].Disk)
	}
	if acc.ByType[int(CompNone)].Refd != 8192 {
		t.Errorf("Refd[none] = %d, want 8192", acc.ByType[int(CompNone)].Refd)
	}
	if acc.NRefs != 2 {
		t.Errorf("NRefs = %d, want 2", acc.NRefs)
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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.NExtents != 0 {
		t.Errorf("NExtents = %d, want 0 (hole)", acc.NExtents)
	}
	if acc.Total.Disk != 0 {
		t.Errorf("Total.Disk = %d, want 0 (hole)", acc.Total.Disk)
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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.NExtents != 1 {
		t.Errorf("NExtents = %d, want 1", acc.NExtents)
	}
	if acc.ByType[compPreallocIdx].Disk != 8192 {
		t.Errorf("Disk[prealloc] = %d, want 8192", acc.ByType[compPreallocIdx].Disk)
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

	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err != nil {
		t.Fatalf("searchFileInto: %v", err)
	}

	if acc.NExtents != 514 {
		t.Errorf("NExtents = %d, want 514", acc.NExtents)
	}
	if mock.callCount != 2 {
		t.Errorf("callCount = %d, want 2 (retried)", mock.callCount)
	}
}

func TestSearchFileIOCTLError(t *testing.T) {
	mock := &mockIOCTLErr{err: errors.New("ENOTTY")}
	acc := NewSummary()
	if err := searchFileInto(mock, 256, acc); err == nil {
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
	// Two files sharing the same Summary, with the same disk_bytenr (reflink)
	acc := NewSummary()

	mock1 := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 256, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
			}},
		},
	}
	if err := searchFileInto(mock1, 256, acc); err != nil {
		t.Fatalf("searchFileInto 1: %v", err)
	}

	// First file counts the extent
	if acc.NExtents != 1 {
		t.Errorf("after file1: NExtents = %d, want 1", acc.NExtents)
	}

	mock2 := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 1, items: []mockItem{
				{transID: 100, objectID: 257, offset: 0, itemType: BTRFS_EXTENT_DATA_KEY,
					data: makeExtentData(0, BTRFS_FILE_EXTENT_REG, 0x100000, 4096, 4096, 4096)},
			}},
		},
	}
	if err := searchFileInto(mock2, 257, acc); err != nil {
		t.Fatalf("searchFileInto 2: %v", err)
	}

	// Second file should NOT count extent again (global dedup)
	if acc.NExtents != 1 {
		t.Errorf("after file2: NExtents = %d, want 1 (global dedup)", acc.NExtents)
	}
	// But refd should count for both
	if acc.ByType[int(CompNone)].Refd != 8192 {
		t.Errorf("Refd[none] = %d, want 8192", acc.ByType[int(CompNone)].Refd)
	}
	if acc.NRefs != 2 {
		t.Errorf("NRefs = %d, want 2", acc.NRefs)
	}
}

func BenchmarkSearchFile(b *testing.B) {
	mock := &mockIOCTL{
		responses: []mockResponse{
			{nrItems: 10, items: func() []mockItem {
				items := make([]mockItem, 10)
				for i := range items {
					items[i] = mockItem{
						transID: 100, objectID: 256, offset: uint64(i * 4096),
						itemType: BTRFS_EXTENT_DATA_KEY,
						data:     makeExtentData(0, BTRFS_FILE_EXTENT_REG, uint64(0x100000+i*0x1000), 4096, 4096, 4096),
					}
				}
				return items
			}()},
		},
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		mock.callCount = 0
		acc := NewSummary()
		if err := searchFileInto(mock, 256, acc); err != nil {
			b.Fatal(err)
		}
	}
}
