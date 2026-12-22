# Runs `go test` with this repo's required CGO_ENABLED=1 + MinGW-on-PATH
# setup (see CLAUDE.md's "Commands" section -- cmd/longbox-reader's Fyne
# desktop driver needs cgo, and go test ./... always tries to compile
# every package under ./...). Unlike scripts\verify.ps1 (build+vet+fmt+test over
# the whole repo), this just runs `go test` with whatever package
# patterns/flags you pass through -- for fast iteration on a subset of
# packages during development. Run scripts\verify.ps1 before committing/finishing
# a task for the full CI-equivalent check.
#
# Usage: .\scripts\test.ps1 ./internal/reader/... -v
#        .\scripts\test.ps1 ./... -race -count=1

# GOFLAGS -tags=no_emoji drops Fyne's bundled emoji font: Fyne re-parses
# its whole fallback font list once per theme scope x text style, and that
# 4MB font was ~50MB of heap across them. Emoji fall back to system fonts.

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\.."
try {
# LONGBOX_MINGW_BIN overrides the MinGW location (CI runners differ).
$mingwBin = if ($env:LONGBOX_MINGW_BIN) { $env:LONGBOX_MINGW_BIN } else { "C:\ProgramData\mingw64\mingw64\bin" }
$env:PATH = "$mingwBin;$env:PATH"
$env:CGO_ENABLED = "1"
$env:GOFLAGS = "-tags=no_emoji"

go test @args
$exitCode = $LASTEXITCODE

Remove-Item Env:\CGO_ENABLED
Remove-Item Env:\GOFLAGS

exit $exitCode
} finally {
    Pop-Location
}
