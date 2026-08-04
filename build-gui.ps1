# Rebuilds cmd/longbox-reader (the Fyne GUI). Needs CGO_ENABLED=1 + a C
# compiler on PATH -- Fyne's desktop driver pulls in glfw/OpenGL, unlike
# the rest of this repo. See CLAUDE.md's "Building the GUI" note.

$env:PATH = "C:\ProgramData\mingw64\mingw64\bin;$env:PATH"
$env:CGO_ENABLED = "1"

go build -o bin\longbox-reader.exe .\cmd\longbox-reader
$buildExitCode = $LASTEXITCODE

Remove-Item Env:\CGO_ENABLED

if ($buildExitCode -eq 0) {
    Write-Host "Built bin\longbox-reader.exe" -ForegroundColor Green
} else {
    Write-Host "Build failed (exit code $buildExitCode)" -ForegroundColor Red
}
exit $buildExitCode
