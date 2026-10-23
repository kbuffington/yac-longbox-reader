# Activates the running longbox-reader window and sends it a sequence
# of keystrokes via SendKeys, for driving the app during manual UI
# verification (this is a native desktop app with no browser-based
# automation available).
#
# Usage: .\scripts\debug\send-keys.ps1 -Keys "{BACKSPACE}"
#        .\scripts\debug\send-keys.ps1 -Keys "{DOWN}{DOWN}{ENTER}"
# SendKeys syntax: https://learn.microsoft.com/dotnet/api/system.windows.forms.sendkeys

param(
    [Parameter(Mandatory = $true)]
    [string]$Keys
)

# Paths below are repo-relative; run from anywhere.
Push-Location "$PSScriptRoot\..\.."
try {

Add-Type -AssemblyName System.Windows.Forms

Add-Type @"
using System;
using System.Runtime.InteropServices;
public class Win32Focus {
    [DllImport("user32.dll")]
    public static extern bool SetForegroundWindow(IntPtr hWnd);
}
"@

$proc = Get-Process -Name "longbox-reader" -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $proc -or $proc.MainWindowHandle -eq [IntPtr]::Zero) {
    Write-Host "longbox-reader window not found" -ForegroundColor Red
    exit 1
}

[Win32Focus]::SetForegroundWindow($proc.MainWindowHandle) | Out-Null
Start-Sleep -Milliseconds 300
[System.Windows.Forms.SendKeys]::SendWait($Keys)
Write-Host "Sent keys: $Keys" -ForegroundColor Green
} finally {
    Pop-Location
}
