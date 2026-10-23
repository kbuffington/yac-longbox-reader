# Captures a screenshot of the running longbox-reader window (falls
# back to the full primary screen if the window can't be found) and
# saves it as a PNG. Useful for visually verifying Fyne UI changes,
# since this is a native desktop app with no browser-based inspection
# available.
#
# Usage: .\scripts\debug\screenshot.ps1 [-Path <output.png>] [-ProcessId <pid>]
#
# -ProcessId picks one instance when several are running (default: the
# first found).

param(
    [string]$Path = "screenshot.png",
    [int]$ProcessId = 0
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing

Add-Type @"
using System;
using System.Runtime.InteropServices;
public class Win32Screenshot {
    [DllImport("user32.dll")]
    public static extern bool GetWindowRect(IntPtr hWnd, out RECT lpRect);
    [DllImport("user32.dll")]
    public static extern bool SetForegroundWindow(IntPtr hWnd);
    public struct RECT { public int Left; public int Top; public int Right; public int Bottom; }
}
"@

if ($ProcessId) {
    $proc = Get-Process -Id $ProcessId -ErrorAction SilentlyContinue
} else {
    $proc = Get-Process -Name "longbox-reader" -ErrorAction SilentlyContinue | Select-Object -First 1
}
if (-not $proc -or $proc.MainWindowHandle -eq [IntPtr]::Zero) {
    Write-Host "longbox-reader window not found -- capturing full screen instead" -ForegroundColor Yellow
    $bounds = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
} else {
    [Win32Screenshot]::SetForegroundWindow($proc.MainWindowHandle) | Out-Null
    Start-Sleep -Milliseconds 300
    $rect = New-Object Win32Screenshot+RECT
    [Win32Screenshot]::GetWindowRect($proc.MainWindowHandle, [ref]$rect) | Out-Null
    $bounds = [System.Drawing.Rectangle]::FromLTRB($rect.Left, $rect.Top, $rect.Right, $rect.Bottom)
}

$bmp = New-Object System.Drawing.Bitmap($bounds.Width, $bounds.Height)
$graphics = [System.Drawing.Graphics]::FromImage($bmp)
$graphics.CopyFromScreen($bounds.Location, [System.Drawing.Point]::Empty, $bounds.Size)
$bmp.Save($Path, [System.Drawing.Imaging.ImageFormat]::Png)
$graphics.Dispose()
$bmp.Dispose()

Write-Host "Saved screenshot to $Path" -ForegroundColor Green
} finally {
    Pop-Location
}
