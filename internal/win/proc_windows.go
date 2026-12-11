//go:build windows

// Package win finds and freezes MEMZ processes and talks to physical disks.
package win

import (
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ntdll     = windows.NewLazySystemDLL("ntdll.dll")
	user32    = windows.NewLazySystemDLL("user32.dll")
	ntSuspend = ntdll.NewProc("NtSuspendProcess")
	ntResume  = ntdll.NewProc("NtResumeProcess")
	enumWin   = user32.NewProc("EnumWindows")
	className = user32.NewProc("GetClassNameW")
	winPID    = user32.NewProc("GetWindowThreadProcessId")
)

type Process struct {
	PID    uint32
	Path   string
	Args   []string
	Handle windows.Handle
}

func inspect(pid uint32) (p Process, ok bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_SUSPEND_RESUME|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return p, false
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		windows.CloseHandle(h)
		return p, false
	}
	p = Process{PID: pid, Path: windows.UTF16ToString(buf[:n]), Handle: h}
	info := make([]byte, 65536)
	var size uint32
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&info[0]), uint32(len(info)), &size) == nil {
		cmd := (*windows.NTUnicodeString)(unsafe.Pointer(&info[0])).String()
		p.Args, _ = windows.DecomposeCommandLine(cmd)
	}
	return p, true
}

// hasArg looks for MEMZ's "/watchdog" or "/main" argument.
func (p Process) HasArg(a string) bool {
	for _, x := range p.Args[min(1, len(p.Args)):] {
		if strings.EqualFold(x, a) {
			return true
		}
	}
	return false
}

// windowOwners returns the processes that own a top-level window of the given class.
func windowOwners(class string) map[uint32]bool {
	owners := map[uint32]bool{}
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var name [64]uint16
		n, _, _ := className.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		if windows.UTF16ToString(name[:n]) == class {
			var pid uint32
			winPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			owners[pid] = true
		}
		return 1
	})
	enumWin.Call(cb, 0)
	return owners
}

// FindMEMZ returns every process of an image that behaves like MEMZ: copies started
// with /watchdog, at least one of which owns MEMZ's hidden window class "hax".
func FindMEMZ() ([]Process, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	hax := windowOwners("hax")
	byImage := map[string][]Process{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == windows.GetCurrentProcessId() {
			continue
		}
		if p, ok := inspect(e.ProcessID); ok {
			k := strings.ToLower(p.Path)
			byImage[k] = append(byImage[k], p)
		}
	}
	var found []Process
	for _, group := range byImage {
		watchdog, window := false, false
		for _, p := range group {
			watchdog = watchdog || p.HasArg("/watchdog")
			window = window || hax[p.PID]
		}
		for _, p := range group {
			if watchdog && window {
				found = append(found, p)
			} else {
				windows.CloseHandle(p.Handle)
			}
		}
	}
	return found, nil
}

// Freeze suspends every process. MEMZ's watchdogs react to a process disappearing,
// not to one being suspended, so nothing may be killed before all are frozen.
func Freeze(ps []Process) (failed int) {
	for _, p := range ps {
		if r, _, _ := ntSuspend.Call(uintptr(p.Handle)); r != 0 {
			failed++
		}
	}
	return failed
}

func Resume(ps []Process) {
	for _, p := range ps {
		ntResume.Call(uintptr(p.Handle))
	}
}

// Kill terminates frozen processes; they never run again in between.
func Kill(ps []Process) (failed int) {
	for _, p := range ps {
		if windows.TerminateProcess(p.Handle, 0) != nil {
			failed++
			continue
		}
		windows.WaitForSingleObject(p.Handle, 5000)
	}
	return failed
}
