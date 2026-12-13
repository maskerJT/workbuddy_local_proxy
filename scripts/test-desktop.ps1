# Use a fresh, synthetic profile in an isolated Windows runner. Do not log
# clipboard data, prompts or credentials. The only screenshot is our test app.
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'Desktop smoke test needs an isolated runner' }
$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path -LiteralPath '.\WorkBuddy Proxy.exe').Path
if ($env:DESKTOP_TEST_VARIANT -eq 'portable') {
  $exe = (Copy-Item -LiteralPath $exe -Destination '.\WorkBuddy-Proxy-x64.exe' -PassThru).FullName
}
$profileDir = Join-Path $env:RUNNER_TEMP ('desktop-' + [guid]::NewGuid())
$settings = Join-Path $profileDir '.workbuddy'
[void][IO.Directory]::CreateDirectory($settings)
$mcpFile = Join-Path $settings 'mcp.json'
@{mcpServers=@{'openai-images'=@{type='stdio';command=$exe;args=@('-image-mcp')}}} |
  ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $mcpFile -Encoding utf8NoBOM
$initial = (Get-FileHash -LiteralPath $mcpFile).Hash
$client = Join-Path $profileDir 'Programs\WorkBuddy\WorkBuddy.exe'
[void][IO.Directory]::CreateDirectory((Split-Path $client))
go build -ldflags="-H=windowsgui" -o "$client" ./scripts/testdata/workbuddy.go
if ($LASTEXITCODE -ne 0) { throw 'Client fixture build failed' }
Add-Type -AssemblyName System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class DesktopTest {
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr FindWindow(string name,string title);
  [DllImport("user32.dll")] public static extern IntPtr GetDlgItem(IntPtr hwnd,int id);
  [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr hwnd,IntPtr dc,uint flags);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr hwnd,out RECT area);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hwnd,uint msg,IntPtr w,IntPtr l);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hwnd,out uint pid);
  public struct RECT { public int x,y,w,h; }
}
'@
function Start-TestApp([bool]$MCP) {
  $si = [Diagnostics.ProcessStartInfo]::new($exe)
  $si.UseShellExecute = $false
  $si.Environment['USERPROFILE'] = $profileDir
  $si.Environment['LOCALAPPDATA'] = $profileDir
  if ($MCP) {
    $si.ArgumentList.Add('-image-mcp')
    $si.RedirectStandardInput = $si.RedirectStandardOutput = $true
    $si.StandardInputEncoding = $si.StandardOutputEncoding = [Text.UTF8Encoding]::new($false)
  }
  return [Diagnostics.Process]::Start($si)
}
function Read-Reply($proc) {
  $line = $proc.StandardOutput.ReadLineAsync()
  if (!$line.Wait(8000) -or !$line.Result) { throw 'No protocol response' }
  return ($line.Result | ConvertFrom-Json)
}
function Capture-Window($handle) {
  $area = [DesktopTest+RECT]::new()
  if (![DesktopTest]::GetClientRect($handle,[ref]$area) -or $area.w -lt 600) { throw 'Invalid window dimensions' }
  $bm = [Drawing.Bitmap]::new($area.w,$area.h)
  $g = [Drawing.Graphics]::FromImage($bm)
  $dc = $g.GetHdc()
  try { $ok = [DesktopTest]::PrintWindow($handle,$dc,3) }
  finally { $g.ReleaseHdc($dc); $g.Dispose() }
  if (!$ok) { throw 'App rendering failed' }
  $bm.Save((Join-Path $pwd 'window.png'),[Drawing.Imaging.ImageFormat]::Png)
  $bm.Dispose()
}
$gui = Start-TestApp $false
try {
  $limit = (Get-Date).AddSeconds(15)
  do {
    if ($gui.HasExited) { throw "App exited with $($gui.ExitCode)" }
    Start-Sleep -Milliseconds 250
    $hwnd = [DesktopTest]::FindWindow('WorkBuddyLocalProxy.Desktop','WorkBuddy Proxy')
  } until ($hwnd -ne [IntPtr]::Zero -or (Get-Date) -gt $limit)
  [uint32]$owner = 0
  [void][DesktopTest]::GetWindowThreadProcessId($hwnd,[ref]$owner)
  if ($owner -ne $gui.Id) { throw 'Missing desktop window' }
  $limit = (Get-Date).AddSeconds(6)
  while (!(Test-Path -LiteralPath (Join-Path $profileDir 'client-started'))) {
    if ((Get-Date) -gt $limit) { throw 'Client did not start automatically' }
    Start-Sleep -Milliseconds 100
  }
  $health = Invoke-RestMethod 'http://127.0.0.1:8765/healthz' -NoProxy -TimeoutSec 4
  if (!$health.version -or $health.requests -ne 0) { throw 'Desktop chat did not start cleanly' }
  $second = Start-TestApp $false
  if (!$second.WaitForExit(5000) -or $second.ExitCode -ne 0) { throw 'Duplicate launch did not focus existing window' }
  $proc = Start-TestApp $true
  try {
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"ci","version":"1"}}}')
    if ((Read-Reply $proc).result.protocolVersion -ne '2025-06-18') { throw 'GUI stdio startup failed' }
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","method":"notifications/initialized"}')
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":2,"method":"tools/list"}')
    if ((Read-Reply $proc).result.tools[0].name -ne 'openai_generate_image') { throw 'Tool discovery failed' }
    # No chat has been made, so this must stop in the desktop process before consent or billing.
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"openai_generate_image","arguments":{"prompt":"offline test"}}}')
    $result = Read-Reply $proc
    if (!$result.result.isError -or $result.result.content[0].text -notmatch '普通对话') {
      throw "Unexpected pre-chat error. $($result.result.content[0].text)"
    }
    Start-Sleep -Milliseconds 1600
    Capture-Window $hwnd
    # Exercise the native clipboard and ensure the toggle revokes reuse.
    $copy = [DesktopTest]::GetDlgItem($hwnd,102)
    $toggle = [DesktopTest]::GetDlgItem($hwnd,106)
    if (!$copy -or !$toggle) { throw 'Native controls missing' }
    [void][DesktopTest]::PostMessage($copy,245,0,0)
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -ne 'http://127.0.0.1:8765/v1') { throw 'Copy endpoint failed' }
    [void][DesktopTest]::PostMessage($toggle,245,0,0)
    Start-Sleep -Milliseconds 500
    [void][DesktopTest]::PostMessage($toggle,245,0,0)
    $proc.StandardInput.Close()
    if (!$proc.WaitForExit(5000)) { throw 'MCP process did not exit' }
  } finally { if (!$proc.HasExited) { $proc.Kill() } }
  if ($initial -cne (Get-FileHash -LiteralPath $mcpFile).Hash) { throw 'Existing settings changed' }
  [void][DesktopTest]::PostMessage($hwnd,16,0,0)
  if (!$gui.WaitForExit(7000) -or $gui.ExitCode -ne 0) { throw 'App did not exit cleanly' }
} finally { if (!$gui.HasExited) { $gui.Kill() } }
