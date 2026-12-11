//go:build windows

package win

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/sys/windows"

	"github.com/Artfical/pA1N-K1ll3r/internal/disk"
)

const (
	ioctlGetDriveLayoutEx = 0x00070050
	ioctlGetDriveGeometry = 0x00070000
	ioctlGetLengthInfo    = 0x0007405c
)

// Disk is \\.\PhysicalDriveN. It deliberately never asks Windows to re-read the
// partition table: the cached copy is what lets us rebuild a wiped one.
type Disk struct{ h windows.Handle }

func Open(n int) (*Disk, error) {
	path, _ := windows.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, n))
	h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return nil, err
	}
	return &Disk{h}, nil
}

func (d *Disk) Close() { windows.FlushFileBuffers(d.h); windows.CloseHandle(d.h) }

func (d *Disk) seek(off int64) error {
	_, err := windows.Seek(d.h, off, io.SeekStart)
	return err
}

func (d *Disk) ReadAt(p []byte, off int64) (int, error) {
	if err := d.seek(off); err != nil {
		return 0, err
	}
	var n uint32
	err := windows.ReadFile(d.h, p, &n, nil)
	if err == nil && int(n) != len(p) {
		err = io.ErrUnexpectedEOF
	}
	return int(n), err
}

func (d *Disk) WriteAt(p []byte, off int64) (int, error) {
	if err := d.seek(off); err != nil {
		return 0, err
	}
	var n uint32
	err := windows.WriteFile(d.h, p, &n, nil)
	if err == nil && int(n) != len(p) {
		err = io.ErrShortWrite
	}
	return int(n), err
}

func (d *Disk) ioctl(code uint32, out []byte) error {
	var n uint32
	return windows.DeviceIoControl(d.h, code, nil, 0, &out[0], uint32(len(out)), &n, nil)
}

// Sectors returns the disk size, refusing sector sizes other than 512.
func (d *Disk) Sectors() (uint64, error) {
	g := make([]byte, 256)
	if err := d.ioctl(ioctlGetDriveGeometry, g); err != nil {
		return 0, err
	}
	// DISK_GEOMETRY.BytesPerSector
	if s := binary.LittleEndian.Uint32(g[20:]); s != disk.SectorSize {
		return 0, fmt.Errorf("sector size %d is not supported yet", s)
	}
	l := make([]byte, 8)
	if err := d.ioctl(ioctlGetLengthInfo, l); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(l) / disk.SectorSize, nil
}

// LiveLayout returns the partition layout the running Windows still holds.
func (d *Disk) LiveLayout(total uint64) (*disk.Layout, error) {
	b := make([]byte, 48+144*128)
	if err := d.ioctl(ioctlGetDriveLayoutEx, b); err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	style, count := le.Uint32(b), le.Uint32(b[4:])
	if style > 1 || count == 0 || count > 128 {
		return nil, errors.New("windows holds no partition layout for this disk")
	}
	l := &disk.Layout{GPT: style == 1, TotalSectors: total}
	if l.GPT {
		copy(l.DiskGUID[:], b[8:24])
	} else {
		l.Signature = le.Uint32(b[8:])
		count = min(count, 4) // the primary table; logical partitions live in EBRs MEMZ does not reach
	}
	for i := uint32(0); i < count; i++ {
		e := b[48+144*i:]
		p := disk.Partition{
			Start:   le.Uint64(e[8:]) / disk.SectorSize,
			Sectors: le.Uint64(e[16:]) / disk.SectorSize,
		}
		if l.GPT {
			copy(p.TypeGUID[:], e[32:48])
			copy(p.GUID[:], e[48:64])
			p.Attributes = le.Uint64(e[64:])
			copy(p.Name[:], e[72:144])
			if p.TypeGUID == ([16]byte{}) {
				continue
			}
		} else {
			p.Type, p.Active = e[32], e[33] != 0
			if p.Type == 0 {
				p = disk.Partition{}
			}
		}
		l.Parts = append(l.Parts, p)
	}
	return l, l.Validate()
}

// Elevated reports whether we run as administrator.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// Elevate restarts the program with a UAC prompt.
func Elevate(exe, args string) error {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	arg, _ := windows.UTF16PtrFromString(args)
	return windows.ShellExecute(0, verb, file, arg, nil, windows.SW_SHOWNORMAL)
}

// Hurry raises our priority above the payload threads.
func Hurry() { windows.SetPriorityClass(windows.CurrentProcess(), windows.HIGH_PRIORITY_CLASS) }
