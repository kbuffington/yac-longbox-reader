# Rebuilds cmd/longbox-reader (the Fyne GUI). Needs CGO_ENABLED=1 + a C
# compiler on PATH -- Fyne's desktop driver pulls in glfw/OpenGL, unlike
# the rest of this repo. See CLAUDE.md's "Building the GUI" note.
#
# -Release builds without the console window that a plain `go build`
# leaves attached on Windows (it defaults every .exe to the console
# subsystem) -- pass it for a build meant to be handed out/shipped. The
# default (no -Release) keeps the console, since that's where this app's
# stdout/stderr (panics, print-debugging) actually shows up during
# development. -Release also adds the migrated_fynedo tag: opts in to
# Fyne's fyne.Do threading model, dropping its startup "not been migrated"
# warning and its per-call thread checks. Dev builds keep both, so a UI
# call made off the main goroutine still logs "Error in Fyne call thread".
#
# -Debug compiles in the localhost debug server (pprof + driving endpoints,
# cmd/longbox-reader/debugserver.go) -- opt-in only, never with -Release.
# See CLAUDE.md's "Debug server" section.
#
# -Version v1.2.3 stamps main.version (release packaging).

param(
    [switch]$Release,
    [switch]$Debug,
    [string]$Version = ""
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\.."
try {

if ($Release -and $Debug) {
    Write-Host "-Release and -Debug are mutually exclusive" -ForegroundColor Red
    exit 1
}

# GOFLAGS -tags=no_emoji drops Fyne's bundled emoji font: Fyne re-parses
# its whole fallback font list once per theme scope x text style, and that
# 4MB font was ~50MB of heap across them. Emoji fall back to system fonts.
# LONGBOX_MINGW_BIN overrides the MinGW location (CI runners differ).
$mingwBin = if ($env:LONGBOX_MINGW_BIN) { $env:LONGBOX_MINGW_BIN } else { "C:\ProgramData\mingw64\mingw64\bin" }
$env:PATH = "$mingwBin;$env:PATH"
$env:CGO_ENABLED = "1"
$env:GOFLAGS = if ($Debug) { "-tags=no_emoji,debugserver" } elseif ($Release) { "-tags=no_emoji,migrated_fynedo" } else { "-tags=no_emoji" }

$ldflags = @()
if ($Release) { $ldflags += "-H=windowsgui" }
if ($Version) { $ldflags += "-X main.version=$Version" }
# No empty -ldflags: PS 5.1 drops empty native args, shifting -o into its place.
$buildArgs = @('build')
if ($ldflags) { $buildArgs += @('-ldflags', ($ldflags -join ' ')) }
go @buildArgs -o bin\longbox-reader.exe .\cmd\longbox-reader
$buildExitCode = $LASTEXITCODE

Remove-Item Env:\CGO_ENABLED
Remove-Item Env:\GOFLAGS

if ($buildExitCode -eq 0) {
    $variant = if ($Release) { "release, no console" } elseif ($Debug) { "dev, console attached, DEBUG SERVER on localhost:6061" } else { "dev, console attached" }
    Write-Host "Built bin\longbox-reader.exe ($variant)" -ForegroundColor Green
} else {
    Write-Host "Build failed (exit code $buildExitCode)" -ForegroundColor Red
}
exit $buildExitCode
} finally {
    Pop-Location
}
