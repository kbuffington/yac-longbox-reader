# Builds the MkDocs site into site\site (strict: broken links fail).
# -Serve runs a live-reload preview at http://127.0.0.1:8000 instead.
# Python deps go in scratch\site-venv.
param([switch]$Serve)

Push-Location "$PSScriptRoot\.."
try {
$venv = "scratch\site-venv"
if (-not (Test-Path "$venv\Scripts\python.exe")) { python -m venv $venv }
& "$venv\Scripts\python.exe" -m pip install -q --disable-pip-version-check -r site\requirements.txt
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Push-Location site
if ($Serve) { & "..\$venv\Scripts\mkdocs.exe" serve } else { & "..\$venv\Scripts\mkdocs.exe" build --strict }
$code = $LASTEXITCODE
Pop-Location
exit $code
} finally {
    Pop-Location
}
