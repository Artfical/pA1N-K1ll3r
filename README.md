# pA1N K1ll3r (ASI Malware Analysis) — release 0000: MEMZ

One rescue tool per malware family, from Artfical Security Intelligence (ASI). This first release, **0000**, targets MEMZ: a Windows PC on which the trojan has **just been started and not yet restarted**.

Download the latest build from [db.artfical.com/painkiller](https://db.artfical.com/painkiller) or this repo's [Releases](https://github.com/Artfical/pA1N-K1ll3r/releases).

[![Sponsored by Yiğit Hosting](assets/yigit-hosting.png)](https://yigithosting.com)
Sponsored by [Yiğit Hosting](https://yigithosting.com), which hosts ASI's db.artfical.com and submit.artfical.com.

## What MEMZ does (from its published source)
- Starts five `/watchdog` copies and one `/main` copy; when a copy disappears the others force a blue screen.
- `/main` writes 64 KB over the start of the first disk, wiping the partition table.
- No persistence: nothing is added to the registry or to startup.

## What this tool does
1. Finds MEMZ by behaviour and **freezes** all its processes (nothing is killed yet).
2. Takes the layout from the backup GPT, or from what the running Windows still remembers.
3. Saves the damaged sectors next to the program, rewrites the partition table and reads it back.
4. Only then ends MEMZ and quarantines its file.

Run it as administrator: `pa1nk1ll3r.exe`. `-scan` only reports.

## Limits
- **Do not restart the PC first.** After a restart an MBR disk can no longer be rebuilt by this version.
- 512-byte sectors only. Only the first disk (the one MEMZ attacks) unless `-disk` is given.
- Tested against a harmless imitation on virtual disks, not yet against a real MEMZ sample.
- No warranty. This repository contains no malware.
