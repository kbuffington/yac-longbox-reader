# Rebuilds cmd/enginecli, the CLI smoke-test harness that exercises the
# engine against a real YACReaderLibrary without a GUI. Pure Go like the
# rest of the repo (unlike cmd/longbox-reader) -- no CGO_ENABLED/MinGW
# setup needed. See CLAUDE.md's "CLI smoke-test harness" note.


# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\.."
try {
go build -o bin\enginecli.exe .\cmd\enginecli
$buildExitCode = $LASTEXITCODE

if ($buildExitCode -eq 0) {
    Write-Host "Built bin\enginecli.exe" -ForegroundColor Green
} else {
    Write-Host "Build failed (exit code $buildExitCode)" -ForegroundColor Red
}
exit $buildExitCode
} finally {
    Pop-Location
}
