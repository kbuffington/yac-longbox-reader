# Builds a release exe and zips it with LICENSE, THIRD_PARTY_LICENSES and
# packaging\README.txt. Usage: .\scripts\package-release.ps1 -Version v0.1.0
# Output: bin\longbox-reader-<Version>-windows-x64.zip
param([Parameter(Mandatory)][string]$Version)

Push-Location "$PSScriptRoot\.."
try {
& .\scripts\build-gui.ps1 -Release -Version $Version
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$stage = "scratch\package"
if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
New-Item -ItemType Directory -Force $stage | Out-Null

& .\scripts\gen-licenses.ps1 -Out "$stage\THIRD_PARTY_LICENSES"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Copy-Item bin\longbox-reader.exe, LICENSE, packaging\README.txt $stage

$zip = "bin\longbox-reader-$Version-windows-x64.zip"
if (Test-Path $zip) { Remove-Item $zip }
Compress-Archive -Path "$stage\*" -DestinationPath $zip
Write-Host "Packaged $zip" -ForegroundColor Green
} finally {
    Pop-Location
}
