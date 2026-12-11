package disk

import (
	"bytes"
	"testing"
)

type mem []byte

func (m mem) ReadAt(p []byte, off int64) (int, error)  { return copy(p, m[off:]), nil }
func (m mem) WriteAt(p []byte, off int64) (int, error) { return copy(m[off:], p), nil }

const total = 8192

func wipe(m mem) { // same extent as MEMZ, harmless content
	for i := 0; i < WipedSectors*SectorSize; i++ {
		m[i] = 0
	}
}

func TestGPTRecoversFromBackup(t *testing.T) {
	l := &Layout{GPT: true, TotalSectors: total, DiskGUID: [16]byte{1, 2, 3},
		Parts: []Partition{{Start: 2048, Sectors: 1000, TypeGUID: [16]byte{9}, GUID: [16]byte{7}}, {Start: 4096, Sectors: 2000, TypeGUID: [16]byte{8}, GUID: [16]byte{6}}}}
	d := make(mem, total*SectorSize)
	if err := Write(d, l); err != nil {
		t.Fatal(err)
	}
	want := append(mem(nil), d...)
	wipe(d)
	if TableIntact(d, l) {
		t.Fatal("wiped disk reported intact")
	}
	got, err := FromBackupGPT(d, total)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(d, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(d, want) {
		t.Fatal("recovered disk differs from the original")
	}
}

func TestMBRRebuild(t *testing.T) {
	l := &Layout{Signature: 0xdeadbeef, TotalSectors: total,
		Parts: []Partition{{Start: 2048, Sectors: 1000, Type: 7, Active: true}, {}, {}, {}}}
	d := make(mem, total*SectorSize)
	wipe(d)
	if err := Write(d, l); err != nil {
		t.Fatal(err)
	}
	if !TableIntact(d, l) || IsMEMZ(d) {
		t.Fatal("table not restored")
	}
}

func TestRejectsBadLayouts(t *testing.T) {
	for _, l := range []*Layout{
		{TotalSectors: total},
		{TotalSectors: total, Parts: []Partition{{Start: 2048, Sectors: total, Type: 7}}},
		{TotalSectors: total, Parts: []Partition{{Start: 2048, Sectors: 100, Type: 7}, {Start: 2100, Sectors: 100, Type: 7}}},
	} {
		if Write(make(mem, total*SectorSize), l) == nil {
			t.Fatalf("accepted %+v", l)
		}
	}
}

func TestBootCodeFits(t *testing.T) {
	if len(bootCode) > 440 {
		t.Fatal("boot code overlaps the disk signature")
	}
}
