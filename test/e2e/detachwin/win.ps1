# e2e helper. win.ps1 rect <pid>            -> "left top right bottom" of the process's main window
#             win.ps1 drag x1 y1 x2 y2        -> press at (x1,y1), move in steps, release at (x2,y2)
#             win.ps1 screen                  -> "width height" of the virtual screen
param([string]$cmd, [int]$a, [int]$b, [int]$c, [int]$d)
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class W {
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint x, uint y, uint d, UIntPtr e);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern int GetSystemMetrics(int i);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
}
"@
[void][W]::SetProcessDPIAware()
switch ($cmd) {
  'rect' {
    $p = Get-Process -Id $a
    $r = New-Object W+RECT
    [void][W]::GetWindowRect($p.MainWindowHandle, [ref]$r)
    "$($r.L) $($r.T) $($r.R) $($r.B)"
  }
  'front' { $p = Get-Process -Id $a; [void][W]::SetForegroundWindow($p.MainWindowHandle) }
  'screen' { "$([W]::GetSystemMetrics(78)) $([W]::GetSystemMetrics(79))" }
  'drag' {
    [void][W]::SetCursorPos($a, $b); Start-Sleep -Milliseconds 300
    [W]::mouse_event(0x0002, 0, 0, 0, [UIntPtr]::Zero); Start-Sleep -Milliseconds 300
    $steps = 30
    for ($i = 1; $i -le $steps; $i++) {
      [void][W]::SetCursorPos([int]($a + ($c - $a) * $i / $steps), [int]($b + ($d - $b) * $i / $steps))
      Start-Sleep -Milliseconds 25
    }
    Start-Sleep -Milliseconds 400
    [W]::mouse_event(0x0004, 0, 0, 0, [UIntPtr]::Zero)
  }
}
