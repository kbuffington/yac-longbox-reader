# Launches the already-built bin\longbox-reader.exe detached, so the
# tool call that starts it returns immediately instead of blocking for
# the lifetime of the GUI window. Run .\scripts\build-gui.ps1 first if the exe
# is stale or missing.
#
# -Wait keeps the launcher attached (blocks until the app closes) --
# useful when you want to see its console output land inline, at the
# cost of blocking the calling tool for that whole time.
#
# -LogPath redirects the app's stdout/stderr to a file instead of its
# own console window -- for reading back print-debugging output (e.g.
# fmt.Println) after the fact, since a detached Start-Process launch
# otherwise opens a separate console window this tool can't read from.

param(
    [switch]$Wait,
    [string]$LogPath
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

if (-not (Test-Path bin\longbox-reader.exe)) {
    Write-Host "bin\longbox-reader.exe not found -- run .\scripts\build-gui.ps1 first" -ForegroundColor Red
    exit 1
}

$processArgs = @{ FilePath = "bin\longbox-reader.exe" }
if ($LogPath) {
    $processArgs.RedirectStandardOutput = $LogPath
    $processArgs.RedirectStandardError = "$LogPath.err"
    $processArgs.NoNewWindow = $true
}
if ($Wait) {
    $processArgs.Wait = $true
}

Start-Process @processArgs
if ($LogPath) {
    Write-Host "Launched bin\longbox-reader.exe, logging to $LogPath" -ForegroundColor Green
} else {
    Write-Host "Launched bin\longbox-reader.exe" -ForegroundColor Green
}
} finally {
    Pop-Location
}
