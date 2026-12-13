# Use a fresh, synthetic profile in an isolated Windows runner. Do not log
# clipboard data, prompts or credentials. The only screenshot is our test app.
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
  throw 'Desktop smoke test needs a GitHub-hosted Windows runner'
}
$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path -LiteralPath '.\WorkBuddy Proxy.exe').Path
$portable = $env:DESKTOP_TEST_VARIANT -eq 'portable'
if ($portable) {
  $exe = (Copy-Item -LiteralPath $exe -Destination '.\WorkBuddy-Proxy-x64.exe' -PassThru).FullName
}
$profileDir = Join-Path $env:RUNNER_TEMP ('desktop-' + [guid]::NewGuid())
$settings = Join-Path $profileDir ($portable ? '.workbuddy-ai' : '.workbuddy')
$otherSettings = Join-Path $profileDir ($portable ? '.workbuddy' : '.workbuddy-ai')
[void][IO.Directory]::CreateDirectory($settings)
$mcpFile = Join-Path $settings 'mcp.json'
@{mcpServers=@{'openai-images'=@{type='stdio';command=$exe;args=@('-image-mcp')}}} |
  ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $mcpFile -Encoding utf8NoBOM
$initial = (Get-FileHash -LiteralPath $mcpFile).Hash
$clientName = $portable ? 'WorkBuddy AI' : 'WorkBuddy'
$client = Join-Path $profileDir "Programs\$clientName\$clientName.exe"
[void][IO.Directory]::CreateDirectory((Split-Path $client))
go build -ldflags="-H=windowsgui" -o "$client" ./scripts/testdata/workbuddy.go
if ($LASTEXITCODE -ne 0) { throw 'Client fixture build failed' }
Add-Type -AssemblyName System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class DesktopTest {
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr FindWindow(string name,string title);
  [DllImport("user32.dll")] public static extern IntPtr GetWindow(IntPtr hwnd,uint cmd);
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
function Assert-TestWindow([IntPtr]$handle) {
  [uint32]$owner = 0
  [void][DesktopTest]::GetWindowThreadProcessId($handle,[ref]$owner)
  if ($gui.HasExited -or $owner -ne $gui.Id) { throw 'Unexpected test window owner' }
}
function Send-TestMessage([IntPtr]$handle, [uint32]$message) {
  Assert-TestWindow $handle
  if (![DesktopTest]::PostMessage($handle,$message,0,0)) { throw 'Test window message failed' }
}
function Wait-TestWindow {
  $limit = (Get-Date).AddSeconds(15)
  do {
    if ($gui.HasExited) { throw "App exited with $($gui.ExitCode)" }
    Start-Sleep -Milliseconds 250
    $hwnd = [DesktopTest]::FindWindow('WorkBuddyLocalProxy.Desktop','WorkBuddy Proxy')
  } until ($hwnd -ne [IntPtr]::Zero -or (Get-Date) -gt $limit)
  Assert-TestWindow $hwnd
  return $hwnd
}
function Stop-TestApp($hwnd) {
  Send-TestMessage $hwnd 16
  if (!$gui.WaitForExit(7000) -or $gui.ExitCode -ne 0) { throw 'App did not exit cleanly' }
  if (Test-Path -LiteralPath $otherSettings) { throw 'Created a second WorkBuddy profile' }
}
$gui = Start-TestApp $false
try {
  $hwnd = Wait-TestWindow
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
    Assert-TestWindow $hwnd
    Capture-Window $hwnd
    # Exercise the native clipboard and ensure the toggle revokes reuse.
    $copy = [DesktopTest]::GetDlgItem($hwnd,102)
    $toggle = [DesktopTest]::GetDlgItem($hwnd,106)
    if (!$copy -or !$toggle) { throw 'Native controls missing' }
    Send-TestMessage $copy 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -ne 'http://127.0.0.1:8765/v1') { throw 'Copy endpoint failed' }
    Send-TestMessage $toggle 245
    Start-Sleep -Milliseconds 500
    Send-TestMessage $toggle 245
    $proc.StandardInput.Close()
    if (!$proc.WaitForExit(5000)) { throw 'MCP process did not exit' }
  } finally { if (!$proc.HasExited) { $proc.Kill() } }
  if ($initial -cne (Get-FileHash -LiteralPath $mcpFile).Hash) { throw 'Existing settings changed' }
  Stop-TestApp $hwnd
} finally { if (!$gui.HasExited) { $gui.Kill() } }

# Reuse only the synthetic portable profile. Exercise the real registration
# prompt before any MCP process exists. Never send keys to the foreground.
if ($portable) {
  $fixture = '{"mcpServers":{"other":{"type":"stdio","command":"fixture.exe","args":["keep"]}}}'
  Set-Content -LiteralPath $mcpFile -Value $fixture -Encoding utf8NoBOM
  $gui = Start-TestApp $false
  try {
    $hwnd = Wait-TestWindow
    $limit = (Get-Date).AddSeconds(8)
    do {
      Start-Sleep -Milliseconds 100
      $dialog = [DesktopTest]::FindWindow('#32770','WorkBuddy Proxy')
      if ((Get-Date) -gt $limit) { throw 'Registration prompt missing' }
    } until ($dialog -ne [IntPtr]::Zero)
    Assert-TestWindow $dialog
    if ([DesktopTest]::GetWindow($dialog,4) -ne $hwnd) { throw 'Unexpected dialog owner' } # GW_OWNER
    $yes = [DesktopTest]::GetDlgItem($dialog,6) # IDYES
    Send-TestMessage $yes 245 # BM_CLICK
    $limit = (Get-Date).AddSeconds(8)
    do {
      Start-Sleep -Milliseconds 100
      $servers = (Get-Content -LiteralPath $mcpFile -Raw | ConvertFrom-Json).mcpServers
      if ((Get-Date) -gt $limit) { throw 'Registration did not update the existing profile' }
    } until ($servers.'openai-images')
    $added = $servers.'openai-images'
    if ($added.command -ne $exe -or $added.type -ne 'stdio' -or $added.args.Count -ne 1 -or $added.args[0] -ne '-image-mcp' -or
        $servers.other.command -ne 'fixture.exe' -or $servers.other.type -ne 'stdio' -or $servers.other.args[0] -ne 'keep') {
      throw 'Unexpected registration or damaged existing MCP settings'
    }
    Stop-TestApp $hwnd
  } finally { if (!$gui.HasExited) { $gui.Kill() } }
}
