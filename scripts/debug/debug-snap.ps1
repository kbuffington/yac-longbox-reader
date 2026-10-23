# Takes a heap snapshot from a running -Debug build (scripts\build-gui.ps1 -Debug):
# forces a GC, saves the profile as <OutDir>\heap_<Label>.pb.gz (compare
# two with `go tool pprof -top -inuse_space -base a.pb.gz b.pb.gz`), and
# prints live heap / Go-reserved / Task Manager numbers on one line.
#
# Usage: .\scripts\debug\debug-snap.ps1 -Label before

param(
    [Parameter(Mandatory)][string]$Label,
    [string]$OutDir = "scratch"
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

$base = "http://localhost:6061"
New-Item -ItemType Directory -Force $OutDir | Out-Null
$out = Join-Path $OutDir "heap_$Label.pb.gz"
try {
    Invoke-WebRequest "$base/debug/pprof/heap?gc=1" -OutFile $out -UseBasicParsing
    $txt = (Invoke-WebRequest "$base/debug/pprof/heap?debug=1" -UseBasicParsing).Content
} catch {
    Write-Host "debug server not reachable at $base -- is a -Debug build running?" -ForegroundColor Red
    exit 1
}
function Stat($name) {
    if ($txt -match "# $name = (\d+)") { return [math]::Round([double]$Matches[1] / 1MB) }
    return "?"
}
$p = Get-Process longbox-reader -ErrorAction SilentlyContinue | Select-Object -First 1
$ws = if ($p) { [math]::Round($p.WorkingSet64 / 1MB) } else { "?" }
$commit = if ($p) { [math]::Round($p.PrivateMemorySize64 / 1MB) } else { "?" }
# HeapAlloc right after a forced GC is the live heap.
"{0}: live={1}MB sys={2}MB | WS={3}MB commit={4}MB  ({5})" -f $Label, (Stat "HeapAlloc"), (Stat "Sys"), $ws, $commit, $out
} finally {
    Pop-Location
}
