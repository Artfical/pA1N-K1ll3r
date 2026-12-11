package disk

import (
	"os"
	"testing"
)

func TestWriteBootImage(t *testing.T) {
	img, vbr := os.Getenv("PK_IMG"), os.Getenv("PK_VBR")
	if img == "" {
		t.Skip("used by test/boot_test.sh")
	}
	code, err := os.ReadFile(vbr)
	if err != nil {
		t.Fatal(err)
	}
	d := make(mem, total*SectorSize)
	copy(d[2048*SectorSize:], code)
	l := &Layout{TotalSectors: total, Parts: []Partition{{Start: 2048, Sectors: 4096, Type: 7, Active: true}, {}, {}, {}}}
	if err := Write(d, l); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img, d, 0o600); err != nil {
		t.Fatal(err)
	}
}
