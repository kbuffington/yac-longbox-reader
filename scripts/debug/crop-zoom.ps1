# Crops a rectangular region out of an existing screenshot PNG and
# scales it up, for zooming into a small UI detail (e.g. a single grid
# tile) that's too small to inspect clearly in the full screenshot.
#
# Usage: .\scripts\debug\crop-zoom.ps1 -InPath shot.png -OutPath crop.png -X 20 -Y 85 -Width 135 -Height 250 -Scale 3

param(
    [Parameter(Mandatory = $true)][string]$InPath,
    [Parameter(Mandatory = $true)][string]$OutPath,
    [Parameter(Mandatory = $true)][int]$X,
    [Parameter(Mandatory = $true)][int]$Y,
    [Parameter(Mandatory = $true)][int]$Width,
    [Parameter(Mandatory = $true)][int]$Height,
    [int]$Scale = 3
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

Add-Type -AssemblyName System.Drawing

$src = [System.Drawing.Image]::FromFile((Resolve-Path $InPath))
$cropRect = New-Object System.Drawing.Rectangle($X, $Y, $Width, $Height)

$cropped = New-Object System.Drawing.Bitmap($Width, $Height)
$g = [System.Drawing.Graphics]::FromImage($cropped)
$g.DrawImage($src, (New-Object System.Drawing.Rectangle(0, 0, $Width, $Height)), $cropRect, [System.Drawing.GraphicsUnit]::Pixel)
$g.Dispose()
$src.Dispose()

$scaledWidth = $Width * $Scale
$scaledHeight = $Height * $Scale
$zoomed = New-Object System.Drawing.Bitmap($scaledWidth, $scaledHeight)
$gz = [System.Drawing.Graphics]::FromImage($zoomed)
$gz.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::NearestNeighbor
$gz.DrawImage($cropped, 0, 0, $scaledWidth, $scaledHeight)
$gz.Dispose()
$cropped.Dispose()

$zoomed.Save($OutPath, [System.Drawing.Imaging.ImageFormat]::Png)
$zoomed.Dispose()

Write-Host "Saved cropped/zoomed image to $OutPath" -ForegroundColor Green
} finally {
    Pop-Location
}
