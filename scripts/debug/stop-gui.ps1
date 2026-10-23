# Stops any running bin\longbox-reader.exe instance (e.g. one launched
# via scripts\debug\run-gui.ps1) -- run this before scripts\build-gui.ps1 when the exe is
# still running, since Windows won't let the build overwrite it
# otherwise. Silently no-ops if no instance is running.


# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {
$proc = Get-Process longbox-reader -ErrorAction SilentlyContinue
if (-not $proc) {
    Write-Host "No running longbox-reader instance found" -ForegroundColor Yellow
    exit 0
}

$proc | Stop-Process -Force
Start-Sleep -Milliseconds 300
Write-Host "Stopped longbox-reader" -ForegroundColor Green
} finally {
    Pop-Location
}
