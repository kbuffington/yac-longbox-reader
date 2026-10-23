# Runs scripts\test.ps1 -v with the given package patterns/flags, filtering
# output down to FAIL lines and each package's final ok/FAIL summary --
# cuts out the noisy per-test PASS lines while still surfacing failures.
# Captures scripts\test.ps1's own exit code before the pipe (Select-String's own
# exit code would otherwise clobber it, since it always succeeds as a
# filter regardless of what it matched).
#
# Usage: .\scripts\test-quiet.ps1 ./internal/library/...
#        .\scripts\test-quiet.ps1 ./internal/library/... -run TestView_KeyPageUpDown
#        .\scripts\test-quiet.ps1 ./...


# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\.."
try {
$output = & "$PSScriptRoot\test.ps1" @args -v 2>&1
$exitCode = $LASTEXITCODE

$output | Select-String -Pattern "FAIL|^ok"

exit $exitCode
} finally {
    Pop-Location
}
