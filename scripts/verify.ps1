# Runs this repo's full CI-equivalent check: build, vet, gofmt, test.
# Needs CGO_ENABLED=1 + a C compiler on PATH -- cmd/longbox-reader (Fyne's
# desktop driver) requires cgo, and go build/vet/test ./... always try to
# compile every package under ./..., including that one. See CLAUDE.md's
# "Commands" and "Race detector" notes.
#
# -Race also runs go test with -race (needs the same cgo setup, since the
# race detector itself is a C/C++ runtime regardless of whether this
# project's own code uses cgo).

param(
    [switch]$Race
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\.."
try {

# GOFLAGS -tags=no_emoji drops Fyne's bundled emoji font: Fyne re-parses
# its whole fallback font list once per theme scope x text style, and that
# 4MB font was ~50MB of heap across them. Emoji fall back to system fonts.
# LONGBOX_MINGW_BIN overrides the MinGW location (CI runners differ).
$mingwBin = if ($env:LONGBOX_MINGW_BIN) { $env:LONGBOX_MINGW_BIN } else { "C:\ProgramData\mingw64\mingw64\bin" }
$env:PATH = "$mingwBin;$env:PATH"
$env:CGO_ENABLED = "1"
$env:GOFLAGS = "-tags=no_emoji"

$exitCode = 0

Write-Host "==> go build ./..." -ForegroundColor Cyan
go build ./...
if ($LASTEXITCODE -ne 0) { $exitCode = $LASTEXITCODE }

Write-Host "==> go vet ./..." -ForegroundColor Cyan
go vet ./...
if ($LASTEXITCODE -ne 0) { $exitCode = $LASTEXITCODE }

Write-Host "==> go vet ./... (debugserver tag)" -ForegroundColor Cyan
$env:GOFLAGS = "-tags=no_emoji,debugserver"
go vet ./...
if ($LASTEXITCODE -ne 0) { $exitCode = $LASTEXITCODE }
$env:GOFLAGS = "-tags=no_emoji"

Write-Host "==> gofmt -l ." -ForegroundColor Cyan
$unformatted = gofmt -l .
if ($unformatted) {
    Write-Host $unformatted -ForegroundColor Red
    Write-Host "gofmt found unformatted files (see above)" -ForegroundColor Red
    $exitCode = 1
}

Write-Host "==> go test ./..." -ForegroundColor Cyan
if ($Race) {
    go test ./... -race -count=1
} else {
    go test ./...
}
if ($LASTEXITCODE -ne 0) { $exitCode = $LASTEXITCODE }

Remove-Item Env:\CGO_ENABLED
Remove-Item Env:\GOFLAGS

if ($exitCode -eq 0) {
    Write-Host "All checks passed" -ForegroundColor Green
} else {
    Write-Host "One or more checks failed (see above)" -ForegroundColor Red
}
exit $exitCode
} finally {
    Pop-Location
}
