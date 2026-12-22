# Writes THIRD_PARTY_LICENSES for the release zip: the LICENSE/COPYING/
# NOTICE files of every module compiled into the release exe (go list
# -deps), plus packaging\pdfium-notice.txt. Fails if a module has none.
# (go-licenses v1.6.0 breaks on Go 1.25's toolchain stdlib, hence this.)
# Usage: .\scripts\gen-licenses.ps1 -Out scratch\THIRD_PARTY_LICENSES
param([Parameter(Mandatory)][string]$Out)

Push-Location "$PSScriptRoot\.."
try {
# LONGBOX_MINGW_BIN overrides the MinGW location (CI runners differ).
$mingwBin = if ($env:LONGBOX_MINGW_BIN) { $env:LONGBOX_MINGW_BIN } else { "C:\ProgramData\mingw64\mingw64\bin" }
$env:PATH = "$mingwBin;$env:PATH"
$env:CGO_ENABLED = "1"
$env:GOFLAGS = "-tags=no_emoji,migrated_fynedo"

$lines = go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/longbox-reader
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$mods = $lines | Where-Object { $_ } | Sort-Object -Unique

$sb = New-Object System.Text.StringBuilder
[void]$sb.AppendLine("Longbox Reader includes the following third-party software.")
[void]$sb.AppendLine()
$missing = @()
foreach ($m in $mods) {
    $path, $ver, $dir = $m -split '\|', 3
    $files = Get-ChildItem $dir -File | Where-Object { $_.Name -match '^(UN)?LICEN[CS]E|^COPYING|^NOTICE' } | Sort-Object Name
    if (-not $files) { $missing += $path; continue }
    foreach ($f in $files) {
        [void]$sb.AppendLine(("=" * 78))
        [void]$sb.AppendLine("$path $ver -- $($f.Name)")
        [void]$sb.AppendLine(("=" * 78))
        [void]$sb.AppendLine((Get-Content $f.FullName -Raw))
    }
}
if ($missing) {
    Write-Host "No license file found for: $($missing -join ', ')" -ForegroundColor Red
    exit 1
}
# Go runtime + stdlib are compiled in too.
$goLicense = Join-Path (go env GOROOT) "LICENSE"
[void]$sb.AppendLine(("=" * 78))
[void]$sb.AppendLine("Go runtime and standard library $(go env GOVERSION) -- LICENSE")
[void]$sb.AppendLine(("=" * 78))
[void]$sb.AppendLine((Get-Content $goLicense -Raw))
$extra = "packaging\pdfium-notice.txt"
if (Test-Path $extra) { [void]$sb.AppendLine((Get-Content $extra -Raw)) }
[IO.File]::WriteAllText((Join-Path (Get-Location) $Out), $sb.ToString())
Write-Host "Wrote $Out ($($mods.Count) modules)" -ForegroundColor Green
} finally {
    Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
    Remove-Item Env:\GOFLAGS -ErrorAction SilentlyContinue
    Pop-Location
}
