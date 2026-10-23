# Walks a running -Debug build (scripts\build-gui.ps1 -Debug) through -Count
# distinct comic folders (shuffled with -Seed, so runs are repeatable),
# one every -DelaySeconds, snapshotting (scripts\debug\debug-snap.ps1) every -SnapEvery.
# Ends by waiting out Fyne's 1-minute renderer cache and forcing a repaint
# (expired cache entries are only purged on a repainting frame) before a
# final "<Label>-settled" snapshot -- compare that one, not mid-walk ones.
#
# Usage: .\scripts\debug\debug-walk.ps1 -Count 160 -Label walk

param(
    [int]$Count = 160,
    [int]$SnapEvery = 40,
    [int]$Seed = 1,
    [double]$DelaySeconds = 3,
    [string]$Label = "walk"
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

$base = "http://localhost:6061"
function Nav($path) {
    Invoke-WebRequest "$base/nav?path=$([uri]::EscapeDataString($path))" -UseBasicParsing | Out-Null
}

try {
    $folders = Invoke-RestMethod "$base/folders"
} catch {
    Write-Host "debug server not reachable at $base -- is a -Debug build running?" -ForegroundColor Red
    exit 1
}
$walk = $folders | Get-Random -Count ([math]::Min($Count, $folders.Count)) -SetSeed $Seed
Write-Host "walking $($walk.Count) of $($folders.Count) comic folders"

& "$PSScriptRoot\debug-snap.ps1" -Label "$Label-000"
$i = 0
foreach ($f in $walk) {
    $i++
    Nav $f
    Start-Sleep -Milliseconds ($DelaySeconds * 1000)
    if ($i % $SnapEvery -eq 0) { & "$PSScriptRoot\debug-snap.ps1" -Label ("{0}-{1:D3}" -f $Label, $i) }
}

Write-Host "settling: 70s for Fyne's cache to expire, then a forced repaint"
Start-Sleep -Seconds 70
Nav "/"; Start-Sleep -Seconds 12
Nav $walk[0]; Start-Sleep -Seconds 12
& "$PSScriptRoot\debug-snap.ps1" -Label "$Label-settled"
} finally {
    Pop-Location
}
