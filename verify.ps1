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

$env:PATH = "C:\ProgramData\mingw64\mingw64\bin;$env:PATH"
$env:CGO_ENABLED = "1"

$exitCode = 0

Write-Host "==> go build ./..." -ForegroundColor Cyan
go build ./...
if ($LASTEXITCODE -ne 0) { $exitCode = $LASTEXITCODE }

Write-Host "==> go vet ./..." -ForegroundColor Cyan
go vet ./...
if ($LASTEXITCODE -ne 0) { $exitCode = $LASTEXITCODE }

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

if ($exitCode -eq 0) {
    Write-Host "All checks passed" -ForegroundColor Green
} else {
    Write-Host "One or more checks failed (see above)" -ForegroundColor Red
}
exit $exitCode
