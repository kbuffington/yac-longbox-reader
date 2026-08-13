# Runs test.ps1 -v with the given package patterns/flags, filtering
# output down to FAIL lines and each package's final ok/FAIL summary --
# cuts out the noisy per-test PASS lines while still surfacing failures.
# Captures test.ps1's own exit code before the pipe (Select-String's own
# exit code would otherwise clobber it, since it always succeeds as a
# filter regardless of what it matched).
#
# Usage: .\test-quiet.ps1 ./internal/library/...
#        .\test-quiet.ps1 ./internal/library/... -run TestView_KeyPageUpDown
#        .\test-quiet.ps1 ./...

$output = & "$PSScriptRoot\test.ps1" @args -v 2>&1
$exitCode = $LASTEXITCODE

$output | Select-String -Pattern "FAIL|^ok"

exit $exitCode
