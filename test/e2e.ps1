# End-to-end test on a throw-away virtual disk: break it the way MEMZ does, rescue, re-attach, compare files.
# The real MEMZ is never used; fakememz.exe imitates its watchdogs and overwrites only this test disk.
param([ValidateSet('mbr','gpt')][string]$Style)
$ErrorActionPreference = 'Stop'
$work = Join-Path $env:RUNNER_TEMP "pk-$Style"; New-Item -ItemType Directory -Force $work | Out-Null
$vhd = Join-Path $work 'victim.vhd'
function Diskpart-Run($lines) { $s = Join-Path $work 'dp.txt'; $lines | Set-Content -Encoding ascii $s; diskpart /s $s | Out-Host; if ($LASTEXITCODE) { throw "diskpart failed" } }
function Assert($cond, $msg) { if (-not $cond) { throw "FAILED: $msg" } else { Write-Host "ok: $msg" } }

Diskpart-Run @("create vdisk file=`"$vhd`" maximum=300 type=fixed", "attach vdisk", "convert $Style",
  "create partition primary size=120", "format fs=ntfs quick label=ONE", "assign letter=P",
  "create partition primary", "format fs=ntfs quick label=TWO", "assign letter=Q")
$disk = (Get-DiskImage -ImagePath $vhd | Get-Disk).Number
Assert ($disk -ge 1) "test disk is number $disk, not the system disk"

$hashes = @{}
foreach ($f in 'P:\family-photos.bin', 'Q:\homework.bin') {
  $b = New-Object byte[] (3MB); (New-Object Random).NextBytes($b); [IO.File]::WriteAllBytes($f, $b)
  $hashes[$f] = (Get-FileHash $f).Hash
}
Write-VolumeCache P; Write-VolumeCache Q
$before = Get-Partition -DiskNumber $disk | Select-Object Offset, Size

Copy-Item bin\fakememz.exe, bin\pa1nk1ll3r.exe $work
Remove-Item "$env:TEMP\fakememz-*.txt" -ErrorAction SilentlyContinue
$env:FAKE_DISK = "$disk"
Start-Process (Join-Path $work 'fakememz.exe')
$deadline = (Get-Date).AddSeconds(30)
while (-not (Test-Path "$env:TEMP\fakememz-wiped.txt")) { if ((Get-Date) -gt $deadline) { throw "dummy did not wipe the disk" }; Start-Sleep -Milliseconds 200 }
Start-Sleep -Seconds 3
Assert ((Get-Process fakememz).Count -eq 6) "dummy runs five watchdogs and a main process"

$out = & (Join-Path $work 'pa1nk1ll3r.exe') -disk $disk -yes 2>&1 | Out-String
Write-Host $out
Assert ($LASTEXITCODE -eq 0) "rescue exited cleanly"
Assert ($out -match 'processes found: 6') "all six processes were found"
Assert ($out -match 'partition table intact: false') "the table really was destroyed"
Assert ($out -match 'rewritten and verified') "the table was rewritten"
Start-Sleep -Seconds 2
Assert (-not (Get-Process fakememz -ErrorAction SilentlyContinue)) "no dummy process is left"
Assert (-not (Test-Path "$env:TEMP\fakememz-bsod.txt")) "no watchdog ever fired (no blue screen)"

# The equivalent of a reboot: Windows forgets its cache and reads the disk again.
Diskpart-Run @("select vdisk file=`"$vhd`"", "detach vdisk", "attach vdisk")
Start-Sleep -Seconds 5
$disk = (Get-DiskImage -ImagePath $vhd | Get-Disk).Number
$after = Get-Partition -DiskNumber $disk | Select-Object Offset, Size
Assert (($before | ConvertTo-Json) -eq ($after | ConvertTo-Json)) "partitions are exactly as before"
foreach ($f in $hashes.Keys) {
  if (-not (Test-Path $f)) { Get-Partition -DiskNumber $disk | Where-Object { $_.Size -gt 50MB } | Out-Host }
  Assert ((Test-Path $f) -and (Get-FileHash $f).Hash -eq $hashes[$f]) "$f is byte-for-byte intact"
}
Diskpart-Run @("select vdisk file=`"$vhd`"", "detach vdisk")
Write-Host "PASSED ($Style)"
