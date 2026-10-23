# Prints this app's config.json (internal/config.Path(): %AppData%\
# longbox-reader\config.json on Windows) pretty-printed, for inspecting
# persisted state (active library, bookmarks, window size, etc.) without
# guessing the path inline every time.


# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {
$configPath = Join-Path $env:APPDATA "longbox-reader\config.json"

if (-not (Test-Path $configPath)) {
    Write-Host "No config file found at $configPath" -ForegroundColor Red
    exit 1
}

Write-Host "$configPath" -ForegroundColor Cyan
Get-Content $configPath -Raw | ConvertFrom-Json | ConvertTo-Json -Depth 10
} finally {
    Pop-Location
}
