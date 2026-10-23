# Opens and closes one comic -Count times in a running -Debug build
# (scripts\build-gui.ps1 -Debug), through the Reader's real back path, verifying
# via /state after every step and aborting on any mismatch (a wrong step
# otherwise silently turns the whole run into error dialogs).
# Snapshots (scripts\debug\debug-snap.ps1) every -SnapEvery cycles; ends like
# scripts\debug\debug-walk.ps1 with a cache-expiry wait, a forced repaint, and a final
# "<Label>-settled" snapshot.
#
# Opening a comic writes its last-opened time back to the library -- use
# one that's already read. Get -Folder/-Hash by opening it once by hand
# and reading http://localhost:6061/state (libraryFolder, comicHash).
#
# Usage: .\scripts\debug\debug-reader-cycle.ps1 -Folder "/X-Men/..." -Hash 9130a4... -Count 30

param(
    [Parameter(Mandatory)][string]$Folder,
    [Parameter(Mandatory)][string]$Hash,
    [int]$Count = 30,
    [int]$SnapEvery = 10,
    [string]$Label = "reader"
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

$base = "http://localhost:6061"
function State { Invoke-RestMethod "$base/state" }
function WaitView($view, $what) {
    for ($t = 0; $t -lt 30; $t++) {
        if ((State).view -eq $view) { return }
        Start-Sleep -Milliseconds 500
    }
    Write-Host "ABORT at $what`: view never became '$view' (state: $(State | ConvertTo-Json -Compress))" -ForegroundColor Red
    exit 1
}

try { $s = State } catch {
    Write-Host "debug server not reachable at $base -- is a -Debug build running?" -ForegroundColor Red
    exit 1
}
if ($s.view -ne "library") { Write-Host "start from the Library (view is '$($s.view)')" -ForegroundColor Red; exit 1 }

& "$PSScriptRoot\debug-snap.ps1" -Label "$Label-00"
$open = "$base/open?folder=$([uri]::EscapeDataString($Folder))&hash=$Hash"
for ($i = 1; $i -le $Count; $i++) {
    try { Invoke-WebRequest $open -UseBasicParsing | Out-Null } catch {
        Write-Host "ABORT at open $i`: $($_.ErrorDetails.Message)" -ForegroundColor Red
        exit 1
    }
    WaitView "reader" "open $i"
    Start-Sleep -Seconds 3   # let the first spread and prefetch land
    Invoke-WebRequest "$base/back" -UseBasicParsing | Out-Null
    WaitView "library" "back $i"
    Start-Sleep -Seconds 1
    if ($i % $SnapEvery -eq 0) { & "$PSScriptRoot\debug-snap.ps1" -Label ("{0}-{1:D2}" -f $Label, $i) }
}

Write-Host "settling: 70s for Fyne's cache to expire, then a forced repaint"
Start-Sleep -Seconds 70
$here = (State).libraryFolder
Invoke-WebRequest "$base/nav?path=/" -UseBasicParsing | Out-Null; Start-Sleep -Seconds 12
Invoke-WebRequest "$base/nav?path=$([uri]::EscapeDataString($here))" -UseBasicParsing | Out-Null; Start-Sleep -Seconds 12
& "$PSScriptRoot\debug-snap.ps1" -Label "$Label-settled"
} finally {
    Pop-Location
}
