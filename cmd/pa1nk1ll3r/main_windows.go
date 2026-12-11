//go:build windows

// pA1N K1ll3r rescues a Windows PC on which MEMZ has just been started.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Artfical/pA1N-K1ll3r/internal/disk"
	"github.com/Artfical/pA1N-K1ll3r/internal/win"
)

var (
	scanOnly = flag.Bool("scan", false, "only report; change nothing")
	diskNo   = flag.Int("disk", 0, "physical disk to repair (MEMZ attacks disk 0)")
	yes      = flag.Bool("yes", false, "do not wait for the Enter key")
	force    = flag.Bool("force", false, "repair a broken table even without signs of MEMZ")
)

func say(f string, a ...any) { fmt.Printf(f+"\n", a...) }

func pause() {
	if !*yes {
		fmt.Print("Press Enter to continue... ")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
}

func main() {
	flag.Parse()
	if !win.Elevated() {
		exe, _ := os.Executable()
		if err := win.Elevate(exe, strings.Join(os.Args[1:], " ")); err != nil {
			say("Administrator rights are required: %v", err)
			pause()
			os.Exit(1)
		}
		return
	}
	win.Hurry()
	code := run()
	pause()
	os.Exit(code)
}

func run() int {
	say("pA1N K1ll3r - MEMZ rescue\n")

	// 1. Freeze first, without asking: payloads type and move the mouse.
	memz, err := win.FindMEMZ()
	if err != nil {
		say("Cannot list processes: %v", err)
		return 1
	}
	say("MEMZ processes found: %d", len(memz))
	for _, p := range memz {
		say("  PID %d  %s", p.PID, p.Path)
	}
	if len(memz) > 0 && !*scanOnly {
		if n := win.Freeze(memz); n > 0 {
			say("WARNING: %d processes could not be frozen. Nothing will be killed.", n)
			return 1
		}
		say("All frozen. Do not restart the computer yet.")
	}

	// 2. Look at the disk.
	d, err := win.Open(*diskNo)
	if err != nil {
		say("Cannot open disk %d: %v", *diskNo, err)
		return 1
	}
	defer d.Close()
	total, err := d.Sectors()
	if err != nil {
		say("Cannot read disk %d: %v", *diskNo, err)
		return 1
	}
	head := make([]byte, disk.WipedSectors*disk.SectorSize)
	if _, err := d.ReadAt(head, 0); err != nil {
		say("Cannot read the first sectors: %v", err)
		return 1
	}
	layout, source := knownLayout(d, total)
	if layout == nil {
		say("The partition layout is unknown (%s). Nothing was written; MEMZ stays frozen.", source)
		say("Do not restart. Get help while this window is open.")
		return 1
	}
	infected := disk.IsMEMZ(head) || len(memz) > 0
	intact := disk.TableIntact(d, layout)
	say("Disk %d: %s, %d partitions, layout from %s", *diskNo, style(layout), used(layout), source)
	say("MEMZ boot code on disk: %v   partition table intact: %v", disk.IsMEMZ(head), intact)
	if *scanOnly {
		return 0
	}

	// 3. Repair, keeping a copy of what was there.
	if !intact {
		if !infected && !*force {
			say("The table looks damaged but there is no sign of MEMZ. Use -force to repair anyway.")
			return 1
		}
		if err := saveEvidence(head, layout); err != nil {
			say("Could not save a backup (%v); continuing, the old data is MEMZ's own.", err)
		}
		pause()
		if err := disk.Write(d, layout); err != nil {
			say("REPAIR FAILED: %v", err)
			say("MEMZ stays frozen. Do not restart the computer.")
			return 1
		}
		say("Partition table rewritten and verified.")
	}

	// 4. Only now remove MEMZ.
	if n := win.Kill(memz); n > 0 {
		say("WARNING: %d MEMZ processes could not be ended; a restart will clear them.", n)
	}
	for _, p := range memz {
		if err := os.Rename(p.Path, p.Path+".quarantine"); err == nil {
			say("Quarantined %s", p.Path)
		}
	}
	removeNote()
	say("\nDone. You can restart the computer now.")
	return 0
}

// knownLayout prefers the GPT copy MEMZ cannot reach, then what Windows remembers.
func knownLayout(d *win.Disk, total uint64) (*disk.Layout, string) {
	live, liveErr := d.LiveLayout(total)
	if liveErr == nil && !live.GPT {
		return live, "the running Windows"
	}
	if gpt, err := disk.FromBackupGPT(d, total); err == nil {
		return gpt, "the backup GPT"
	}
	if liveErr == nil {
		return live, "the running Windows"
	}
	return nil, liveErr.Error()
}

func style(l *disk.Layout) string {
	if l.GPT {
		return "GPT"
	}
	return "MBR"
}

func used(l *disk.Layout) (n int) {
	for _, p := range l.Parts {
		if p.Sectors > 0 {
			n++
		}
	}
	return n
}

func saveEvidence(head []byte, l *disk.Layout) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	base := filepath.Join(filepath.Dir(exe), "pa1nk1ll3r-"+time.Now().Format("20060102-150405"))
	j, _ := json.MarshalIndent(l, "", " ")
	if err := os.WriteFile(base+"-layout.json", j, 0o600); err != nil {
		return err
	}
	return os.WriteFile(base+"-first64k.bin", head, 0o600)
}

func removeNote() {
	path := os.Getenv("SystemDrive") + `\note.txt`
	if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), "MEMZ") {
		if os.Remove(path) == nil {
			say("Removed %s", path)
		}
	}
}
