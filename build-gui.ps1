# Rebuilds cmd/longbox-reader (the Fyne GUI). Needs CGO_ENABLED=1 + a C
# compiler on PATH -- Fyne's desktop driver pulls in glfw/OpenGL, unlike
# the rest of this repo. See CLAUDE.md's "Building the GUI" note.
#
# -Release builds without the console window that a plain `go build`
# leaves attached on Windows (it defaults every .exe to the console
# subsystem) -- pass it for a build meant to be handed out/shipped. The
# default (no -Release) keeps the console, since that's where this app's
# stdout/stderr (panics, print-debugging) actually shows up during
# development.

param(
    [switch]$Release
)

$env:PATH = "C:\ProgramData\mingw64\mingw64\bin;$env:PATH"
$env:CGO_ENABLED = "1"

if ($Release) {
    go build -ldflags "-H=windowsgui" -o bin\longbox-reader.exe .\cmd\longbox-reader
} else {
    go build -o bin\longbox-reader.exe .\cmd\longbox-reader
}
$buildExitCode = $LASTEXITCODE

Remove-Item Env:\CGO_ENABLED

if ($buildExitCode -eq 0) {
    $variant = if ($Release) { "release, no console" } else { "debug, console attached" }
    Write-Host "Built bin\longbox-reader.exe ($variant)" -ForegroundColor Green
} else {
    Write-Host "Build failed (exit code $buildExitCode)" -ForegroundColor Red
}
exit $buildExitCode
