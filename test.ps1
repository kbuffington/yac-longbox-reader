# Runs `go test` with this repo's required CGO_ENABLED=1 + MinGW-on-PATH
# setup (see CLAUDE.md's "Commands" section -- cmd/longbox-reader's Fyne
# desktop driver needs cgo, and go test ./... always tries to compile
# every package under ./...). Unlike verify.ps1 (build+vet+fmt+test over
# the whole repo), this just runs `go test` with whatever package
# patterns/flags you pass through -- for fast iteration on a subset of
# packages during development. Run verify.ps1 before committing/finishing
# a task for the full CI-equivalent check.
#
# Usage: .\test.ps1 ./internal/reader/... -v
#        .\test.ps1 ./... -race -count=1

$env:PATH = "C:\ProgramData\mingw64\mingw64\bin;$env:PATH"
$env:CGO_ENABLED = "1"

go test @args
$exitCode = $LASTEXITCODE

Remove-Item Env:\CGO_ENABLED

exit $exitCode
