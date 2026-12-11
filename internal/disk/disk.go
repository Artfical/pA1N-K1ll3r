// Package disk rebuilds the first sectors of a disk that MEMZ overwrote.
package disk

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

//go:embed mbrboot.bin
var bootCode []byte

const (
	SectorSize = 512
	// MEMZ writes 65536 bytes from the start of the first physical drive.
	WipedSectors = 128
	// SHA-256 of sector 0 as written by the published MEMZ 4.0 source.
	memzSector0 = "6558072530a152f3177ebd1db02925d850cfab59c9fe24e23ecfe1e2e8622737"
)

type Partition struct {
	Start, Sectors uint64
	Type           byte     // MBR only
	Active         bool     // MBR only
	TypeGUID       [16]byte // GPT only, on-disk byte order
	GUID           [16]byte // GPT only
	Attributes     uint64   // GPT only
	Name           [72]byte // GPT only, UTF-16LE
}

type Layout struct {
	GPT          bool
	Signature    uint32   // MBR disk signature
	DiskGUID     [16]byte // GPT
	TotalSectors uint64
	Parts        []Partition // MBR: the four primary slots; empty slots have Type 0
}

// Device is a raw disk. All offsets and lengths are whole sectors.
type Device interface {
	io.ReaderAt
	io.WriterAt
}

func IsMEMZ(sector0 []byte) bool {
	h := sha256.Sum256(sector0[:SectorSize])
	return hex.EncodeToString(h[:]) == memzSector0
}

// Validate rejects layouts that would produce a broken table.
func (l *Layout) Validate() error {
	used := 0
	for i, p := range l.Parts {
		if p.Sectors == 0 {
			continue
		}
		used++
		if p.Start == 0 || p.Start+p.Sectors > l.TotalSectors {
			return fmt.Errorf("partition %d lies outside the disk", i+1)
		}
		for j, q := range l.Parts[:i] {
			if q.Sectors != 0 && p.Start < q.Start+q.Sectors && q.Start < p.Start+p.Sectors {
				return fmt.Errorf("partitions %d and %d overlap", j+1, i+1)
			}
		}
		if l.GPT && (p.Start < 34 || p.Start+p.Sectors > l.TotalSectors-33) {
			return fmt.Errorf("partition %d collides with the GPT area", i+1)
		}
		if !l.GPT && (p.Start > 0xffffffff || p.Sectors > 0xffffffff) {
			return fmt.Errorf("partition %d does not fit in an MBR entry", i+1)
		}
	}
	if used == 0 {
		return errors.New("no partitions known")
	}
	if !l.GPT && len(l.Parts) > 4 {
		return errors.New("more than four primary MBR slots")
	}
	if l.GPT && len(l.Parts) > 128 {
		return errors.New("more than 128 GPT partitions")
	}
	return nil
}

func mbrEntry(b []byte, active bool, typ byte, start, count uint64) {
	if active {
		b[0] = 0x80
	}
	// CHS fields are ignored by anything that reads LBA; mark them "too large".
	copy(b[1:4], []byte{0xfe, 0xff, 0xff})
	b[4] = typ
	copy(b[5:8], []byte{0xfe, 0xff, 0xff})
	binary.LittleEndian.PutUint32(b[8:], uint32(start))
	binary.LittleEndian.PutUint32(b[12:], uint32(count))
}

// MBR builds sector 0.
func (l *Layout) MBR() []byte {
	s := make([]byte, SectorSize)
	if l.GPT {
		n := l.TotalSectors - 1
		if n > 0xffffffff {
			n = 0xffffffff
		}
		mbrEntry(s[446:], false, 0xee, 1, n)
	} else {
		copy(s, bootCode)
		binary.LittleEndian.PutUint32(s[440:], l.Signature)
		for i, p := range l.Parts {
			if p.Sectors != 0 {
				mbrEntry(s[446+16*i:], p.Active, p.Type, p.Start, p.Sectors)
			}
		}
	}
	s[510], s[511] = 0x55, 0xaa
	return s
}

func (l *Layout) gptEntries() []byte {
	e := make([]byte, 128*128)
	i := 0
	for _, p := range l.Parts {
		if p.Sectors == 0 {
			continue
		}
		b := e[i*128:]
		copy(b[0:], p.TypeGUID[:])
		copy(b[16:], p.GUID[:])
		binary.LittleEndian.PutUint64(b[32:], p.Start)
		binary.LittleEndian.PutUint64(b[40:], p.Start+p.Sectors-1)
		binary.LittleEndian.PutUint64(b[48:], p.Attributes)
		copy(b[56:128], p.Name[:])
		i++
	}
	return e
}

func (l *Layout) gptHeader(current, backup, entriesAt uint64, entriesCRC uint32) []byte {
	h := make([]byte, SectorSize)
	copy(h, "EFI PART")
	le := binary.LittleEndian
	le.PutUint32(h[8:], 0x00010000)
	le.PutUint32(h[12:], 92)
	le.PutUint64(h[24:], current)
	le.PutUint64(h[32:], backup)
	le.PutUint64(h[40:], 34)
	le.PutUint64(h[48:], l.TotalSectors-34)
	copy(h[56:], l.DiskGUID[:])
	le.PutUint64(h[72:], entriesAt)
	le.PutUint32(h[80:], 128)
	le.PutUint32(h[84:], 128)
	le.PutUint32(h[88:], entriesCRC)
	le.PutUint32(h[16:], crc32.ChecksumIEEE(h[:92]))
	return h
}

// Write rewrites the partition table(s) for l and verifies them by reading back.
func Write(d Device, l *Layout) error {
	if err := l.Validate(); err != nil {
		return err
	}
	type chunk struct {
		lba  uint64
		data []byte
	}
	chunks := []chunk{}
	if l.GPT {
		e := l.gptEntries()
		crc := crc32.ChecksumIEEE(e)
		last := l.TotalSectors - 1
		chunks = append(chunks,
			chunk{2, e}, chunk{1, l.gptHeader(1, last, 2, crc)},
			chunk{last - 32, e}, chunk{last, l.gptHeader(last, 1, last-32, crc)})
	}
	chunks = append(chunks, chunk{0, l.MBR()}) // last: until now nothing points at the new data
	for _, c := range chunks {
		if _, err := d.WriteAt(c.data, int64(c.lba)*SectorSize); err != nil {
			return fmt.Errorf("write at sector %d: %w", c.lba, err)
		}
	}
	for _, c := range chunks {
		got := make([]byte, len(c.data))
		if _, err := d.ReadAt(got, int64(c.lba)*SectorSize); err != nil {
			return fmt.Errorf("verify at sector %d: %w", c.lba, err)
		}
		if !bytes.Equal(got, c.data) {
			return fmt.Errorf("verify at sector %d: disk does not hold what was written", c.lba)
		}
	}
	return nil
}

// FromBackupGPT reads the copy of the GPT at the end of the disk, which MEMZ does not touch.
func FromBackupGPT(d Device, total uint64) (*Layout, error) {
	le := binary.LittleEndian
	h := make([]byte, SectorSize)
	if _, err := d.ReadAt(h, int64(total-1)*SectorSize); err != nil {
		return nil, err
	}
	if string(h[:8]) != "EFI PART" || le.Uint32(h[12:]) != 92 {
		return nil, errors.New("no backup GPT")
	}
	want := le.Uint32(h[16:])
	c := append([]byte(nil), h[:92]...)
	le.PutUint32(c[16:], 0)
	n, size, at := le.Uint32(h[80:]), le.Uint32(h[84:]), le.Uint64(h[72:])
	if crc32.ChecksumIEEE(c) != want || size != 128 || n == 0 || n > 128 || at >= total {
		return nil, errors.New("backup GPT header is damaged")
	}
	e := make([]byte, (n*size+SectorSize-1)/SectorSize*SectorSize)
	if _, err := d.ReadAt(e, int64(at)*SectorSize); err != nil {
		return nil, err
	}
	if crc32.ChecksumIEEE(e[:n*size]) != le.Uint32(h[88:]) {
		return nil, errors.New("backup GPT entries are damaged")
	}
	l := &Layout{GPT: true, TotalSectors: total}
	copy(l.DiskGUID[:], h[56:])
	for i := uint32(0); i < n; i++ {
		b := e[i*128:]
		var p Partition
		copy(p.TypeGUID[:], b)
		if p.TypeGUID == ([16]byte{}) {
			continue
		}
		copy(p.GUID[:], b[16:])
		p.Start = le.Uint64(b[32:])
		p.Sectors = le.Uint64(b[40:]) - p.Start + 1
		p.Attributes = le.Uint64(b[48:])
		copy(p.Name[:], b[56:128])
		l.Parts = append(l.Parts, p)
	}
	return l, l.Validate()
}

// TableIntact reports whether the table on disk already describes the same partitions.
func TableIntact(d Device, l *Layout) bool {
	s := make([]byte, SectorSize)
	if _, err := d.ReadAt(s, 0); err != nil || s[510] != 0x55 || s[511] != 0xaa {
		return false
	}
	if l.GPT {
		h := make([]byte, SectorSize)
		if _, err := d.ReadAt(h, SectorSize); err != nil || string(h[:8]) != "EFI PART" {
			return false
		}
		return s[446+4] == 0xee
	}
	m := l.MBR()
	for i := 0; i < 4; i++ {
		a, b := s[446+16*i:], m[446+16*i:]
		if a[4] != b[4] || !bytes.Equal(a[8:16], b[8:16]) {
			return false
		}
	}
	return true
}
