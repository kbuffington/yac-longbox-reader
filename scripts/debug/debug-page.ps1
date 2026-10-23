# Turns pages in a running -Debug build (scripts\build-gui.ps1 -Debug) through
# the debug server's /next, /prev and /page endpoints -- the Reader's real
# navigation, no keystrokes or window focus needed. Waits for each turn to
# land (polls /state's page) before the next, since a turn sent while one
# is in flight is dropped. Prints the final /state.
#
# Usage: .\scripts\debug\debug-page.ps1 -Next 10        # forward 10 spreads
#        .\scripts\debug\debug-page.ps1 -Prev 3
#        .\scripts\debug\debug-page.ps1 -Page 19        # jump to 0-based page 19
#
# Moves reading progress like a real page turn (written back to the
# library on close). -Next past the last page continues to the next issue
# when that Reader setting is on.

param(
    [int]$Next = 0,
    [int]$Prev = 0,
    [int]$Page = -1,
    [int]$TimeoutMs = 5000
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

$base = "http://localhost:6061"

function State {
    try { return Invoke-RestMethod "$base/state" }
    catch {
        Write-Host "debug server not reachable at $base -- is a -Debug build running?" -ForegroundColor Red
        exit 1
    }
}

# Sends one request and waits until /state's page differs from before (or
# the timeout passes -- e.g. a seek within the current spread, or the
# first/last spread, where nothing moves).
function Step($url) {
    $before = (State).page
    try { Invoke-RestMethod $url | Out-Null }
    catch {
        Write-Host "$url failed: $($_.Exception.Message)" -ForegroundColor Red
        exit 1
    }
    $deadline = (Get-Date).AddMilliseconds($TimeoutMs)
    while ((Get-Date) -lt $deadline) {
        if ((State).page -ne $before) { return }
        Start-Sleep -Milliseconds 50
    }
}

if ((State).view -ne "reader") {
    Write-Host "no comic open" -ForegroundColor Red
    exit 1
}
if ($Page -ge 0) { Step "$base/page?n=$Page" }
for ($i = 0; $i -lt $Next; $i++) { Step "$base/next" }
for ($i = 0; $i -lt $Prev; $i++) { Step "$base/prev" }
State | ConvertTo-Json -Compress
} finally {
    Pop-Location
}
