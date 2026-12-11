//go:build windows

// fakememz is a harmless stand-in used by the tests. It copies how MEMZ guards itself
// (watchdog copies and a hidden "hax" window) and, only on a small non-system test disk,
// overwrites the first 64 KB with a pattern. A "blue screen" is just a marker file.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Artfical/pA1N-K1ll3r/internal/win"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	register = user32.NewProc("RegisterClassExW")
	create   = user32.NewProc("CreateWindowExW")
	defProc  = user32.NewProc("DefWindowProcW")
	getMsg   = user32.NewProc("GetMessageW")
	dispatch = user32.NewProc("DispatchMessageW")
)

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	iconSm                             uintptr
}

func main() {
	switch {
	case len(os.Args) < 2:
		exe, _ := os.Executable()
		for i := 0; i < 5; i++ {
			exec.Command(exe, "/watchdog").Start()
		}
		exec.Command(exe, "/main").Start()
	case os.Args[1] == "/watchdog":
		watchdog()
	case os.Args[1] == "/main":
		wipeTestDisk()
		for {
			time.Sleep(time.Second)
		}
	}
}

func copies() int {
	exe, _ := os.Executable()
	name := strings.ToLower(filepath.Base(exe))
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	n := 0
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.ToLower(windows.UTF16ToString(e.ExeFile[:])) == name {
			n++
		}
	}
	return n
}

func watchdog() {
	go func() {
		time.Sleep(time.Second)
		old := 0
		for {
			n := copies()
			if n < old {
				os.WriteFile(filepath.Join(os.TempDir(), "fakememz-bsod.txt"), []byte("a copy disappeared"), 0o600)
				os.Exit(1)
			}
			old = n
			time.Sleep(10 * time.Millisecond)
		}
	}()
	runtime.LockOSThread()
	name, _ := windows.UTF16PtrFromString("hax")
	c := wndClass{name: name, proc: syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
		r, _, _ := defProc.Call(h, m, w, l)
		return r
	})}
	c.size = uint32(unsafe.Sizeof(c))
	register.Call(uintptr(unsafe.Pointer(&c)))
	create.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 100, 100, 0, 0, 0, 0)
	var msg [64]byte
	for {
		getMsg.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func wipeTestDisk() {
	n, err := strconv.Atoi(os.Getenv("FAKE_DISK"))
	if err != nil || n < 1 {
		return // never the system disk
	}
	d, err := win.Open(n)
	if err != nil {
		return
	}
	defer d.Close()
	if total, err := d.Sectors(); err != nil || total > 1<<21 {
		return // only disks up to 1 GB, the size of a test image
	}
	junk := make([]byte, 128*512)
	for i := range junk {
		junk[i] = byte(i % 251)
	}
	junk[510], junk[511] = 0x55, 0xaa
	for i := 446; i < 510; i++ {
		junk[i] = 0
	}
	if _, err := d.WriteAt(junk, 0); err == nil {
		os.WriteFile(filepath.Join(os.TempDir(), "fakememz-wiped.txt"), []byte("ok"), 0o600)
	}
}
