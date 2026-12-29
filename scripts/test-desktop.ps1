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
  [DllImport("user32.dll",EntryPoint="SendMessageW",CharSet=CharSet.Unicode)] public static extern IntPtr ReadCaption(IntPtr hwnd,uint msg,IntPtr n,System.Text.StringBuilder text);
  [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr hwnd);
  [DllImport("user32.dll")] public static extern bool ShowWindowAsync(IntPtr hwnd,int cmd);
  [DllImport("user32.dll")] public static extern IntPtr GetWindow(IntPtr hwnd,uint cmd);
  [DllImport("user32.dll")] public static extern IntPtr GetDlgItem(IntPtr hwnd,int id);
  [DllImport("user32.dll")] public static extern uint IsDlgButtonChecked(IntPtr hwnd,int id);
  [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr hwnd,IntPtr dc,uint flags);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr hwnd,out RECT area);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr hwnd,uint msg,IntPtr w,IntPtr l);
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
  # The post-upgrade GUI is discovered via Get-Process, not Start(). Keep
  # its process handle open so .NET can read the exit status after WM_CLOSE.
  [void]$gui.Handle
  Write-Host "Closing test app from line $($MyInvocation.ScriptLineNumber) (portable=$portable)"
  Send-TestMessage $hwnd 16
  if (!$gui.WaitForExit(10000)) { throw "Window did not close (line $($MyInvocation.ScriptLineNumber))" }
  if ($gui.ExitCode -ne 0) { throw "Exit status [$($gui.ExitCode)] at line $($MyInvocation.ScriptLineNumber)" }
  if (Test-Path -LiteralPath $otherSettings) { throw 'Created a second WorkBuddy profile' }
}
function Complete-TestDialog($hwnd, [int]$answer) {
  $limit = (Get-Date).AddSeconds(8)
  do {
    Start-Sleep -Milliseconds 100
    $dialog = [DesktopTest]::FindWindow('#32770','WorkBuddy Proxy')
    if ((Get-Date) -gt $limit) { throw 'Expected confirmation dialog missing' }
  } until ($dialog -ne [IntPtr]::Zero)
  Assert-TestWindow $dialog
  if ([DesktopTest]::GetWindow($dialog,4) -ne $hwnd) { throw 'Unexpected dialog owner' } # GW_OWNER
  Send-TestMessage ([DesktopTest]::GetDlgItem($dialog,$answer)) 245 # BM_CLICK on IDYES or IDNO
}
function Select-TestModel($hwnd, [int]$index) {
  $picker = [DesktopTest]::GetDlgItem($hwnd,113)
  Assert-TestWindow $picker
  # CB_SETCURSEL does not generate a notification. Post CBN_SELCHANGE to
  # the owner just as for a keyboard selection, allowing modal confirmation.
  if ([DesktopTest]::SendMessage($picker,0x14e,$index,0).ToInt32() -ne $index -or
      ![DesktopTest]::PostMessage($hwnd,0x111,(0x10000 + 113),$picker)) { throw 'Model selection failed' }
}
function Assert-TestModel($hwnd, [int]$index) {
  $picker = [DesktopTest]::GetDlgItem($hwnd,113)
  Assert-TestWindow $picker
  Assert-TestWindow ([DesktopTest]::GetDlgItem($hwnd,114))
  $limit = (Get-Date).AddSeconds(5)
  do {
    Start-Sleep -Milliseconds 100
    if ((Get-Date) -gt $limit) { throw "Expected model index $index" }
  } until ([DesktopTest]::FindWindow('#32770','WorkBuddy Proxy') -eq [IntPtr]::Zero -and
           [DesktopTest]::SendMessage($picker,0x147,0,0).ToInt32() -eq $index)
}
function Assert-ConfirmationMode($hwnd, [int]$expected) {
  $limit = (Get-Date).AddSeconds(5)
  do {
    Start-Sleep -Milliseconds 100
    Assert-TestWindow $hwnd
    $checked = @(110..112 | Where-Object { [DesktopTest]::IsDlgButtonChecked($hwnd,$_) -eq 1 })
    if ((Get-Date) -gt $limit) { throw "Expected only radio $expected, got [$checked]" }
  } until ($checked.Count -eq 1 -and $checked[0] -eq $expected -and
           [DesktopTest]::FindWindow('#32770','WorkBuddy Proxy') -eq [IntPtr]::Zero)
  $saved = [Microsoft.Win32.Registry]::GetValue('HKEY_CURRENT_USER\Software\WorkBuddyLocalProxy','SkipOpenAIAndGeminiConfirmation',$null)
  if (($expected -eq 112 -and $saved -ne 1) -or ($expected -ne 112 -and $null -ne $saved)) {
    throw 'Unexpected saved image consent preference'
  }
}
function Test-ClientRestore($hwnd) {
  # Start a visible, uniquely titled stand-in and minimize it. The button
  # should restore this process rather than launch another copy.
  $si = [Diagnostics.ProcessStartInfo]::new($client)
  $si.UseShellExecute = $false
  $si.Environment['USERPROFILE'] = $profileDir
  $si.ArgumentList.Add('window')
  $fixture = [Diagnostics.Process]::Start($si)
  try {
    $deadline = (Get-Date).AddSeconds(8)
    do {
      Start-Sleep -Milliseconds 100
      $fixture.Refresh()
      $handle = $fixture.MainWindowHandle
      if ($fixture.HasExited -or (Get-Date) -gt $deadline) { throw 'Client window missing' }
    } until ($handle -ne [IntPtr]::Zero)
    [void][DesktopTest]::ShowWindowAsync($handle,6)
    while (![DesktopTest]::IsIconic($handle)) {
      if ((Get-Date) -gt $deadline) { throw 'Could not minimize test window' }
      Start-Sleep -Milliseconds 100
    }
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,101)) 245
    while ([DesktopTest]::IsIconic($handle)) {
      if ((Get-Date) -gt $deadline) { throw 'Client was not restored' }
      Start-Sleep -Milliseconds 100
    }
  } finally {
    if (!$fixture.HasExited) { $fixture.Kill(); [void]$fixture.WaitForExit(3000) }
  }
}
# A pre-0.7 OpenAI-only opt-in must never authorize the new Gemini tool.
[Microsoft.Win32.Registry]::SetValue('HKEY_CURRENT_USER\Software\WorkBuddyLocalProxy','SkipImageConfirmation',1,[Microsoft.Win32.RegistryValueKind]::DWord)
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
  # Check for the update button without contacting GitHub.
  Assert-TestWindow ([DesktopTest]::GetDlgItem($hwnd,109))
  Assert-ConfirmationMode $hwnd 110
  $second = Start-TestApp $false
  if (!$second.WaitForExit(5000) -or $second.ExitCode -ne 0) { throw 'Duplicate launch did not focus existing window' }
  Test-ClientRestore $hwnd
  $probe = [DesktopTest]::GetDlgItem($hwnd,104)
  Send-TestMessage $probe 245
  $caption = [Text.StringBuilder]::new(64)
  $limit = (Get-Date).AddSeconds(12)
  do {
    Start-Sleep -Milliseconds 100
    [void][DesktopTest]::ReadCaption($probe,13,$caption.Capacity,$caption) # WM_GETTEXT
    if ((Get-Date) -gt $limit) { throw "MCP probe failed. Button $caption" }
  } until ($caption.ToString() -eq '再次检测')
  $proc = Start-TestApp $true
  try {
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"ci","version":"1"}}}')
    if ((Read-Reply $proc).result.protocolVersion -ne '2025-06-18') { throw 'GUI stdio startup failed' }
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","method":"notifications/initialized"}')
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":2,"method":"tools/list"}')
    $tools = (Read-Reply $proc).result.tools
    if ($tools.Count -ne 2 -or $tools[0].name -ne 'openai_generate_image' -or $tools[1].name -ne 'gemini_generate_image') {
      throw 'Dual-provider tool discovery failed'
    }
    # No chat has been made, so this must stop in the desktop process before consent or billing.
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"openai_generate_image","arguments":{"prompt":"offline test"}}}')
    $result = Read-Reply $proc
    if (!$result.result.isError -or $result.result.content[0].text -notmatch 'OpenAI.*普通对话') {
      throw 'Unexpected OpenAI pre-chat error'
    }
    $proc.StandardInput.WriteLine('{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"gemini_generate_image","arguments":{"prompt":"offline test"}}}')
    $result = Read-Reply $proc
    if (!$result.result.isError -or $result.result.content[0].text -notmatch 'Gemini.*普通对话') {
      throw 'Unexpected Gemini pre-chat error'
    }
    Start-Sleep -Milliseconds 1600
    # Independent copy buttons must leave the first item (follow) selected.
    Assert-TestModel $hwnd 0
    Capture-Window $hwnd
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,103)) 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -cne 'gpt-6.2-sol') { throw 'Copy Sol model failed' }
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,114)) 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -cne 'gpt-6.3-astra') { throw 'Copy Astra model failed' }
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,115)) 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -cne 'http://127.0.0.1:8765/gemini/v1') { throw 'Copy Gemini endpoint failed' }
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,116)) 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -cne 'gemini-3.8-flash') { throw 'Copy Gemini model failed' }
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,117)) 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -notmatch 'openai_generate_image') { throw 'Copy OpenAI prompt failed' }
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,118)) 245
    Start-Sleep -Milliseconds 500
    if ((Get-Clipboard -Raw) -notmatch 'gemini_generate_image') { throw 'Copy Gemini prompt failed' }
    Assert-TestModel $hwnd 0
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
  # Decline and accept a temporary pin. Declining a change must restore
  # Astra. Unpin, then leave a pin active to verify restart clears it.
  Select-TestModel $hwnd 2
  Complete-TestDialog $hwnd 7
  Assert-TestModel $hwnd 0
  Select-TestModel $hwnd 2
  Complete-TestDialog $hwnd 6
  Assert-TestModel $hwnd 2
  Select-TestModel $hwnd 1
  Complete-TestDialog $hwnd 7
  Assert-TestModel $hwnd 2
  Select-TestModel $hwnd 1
  Complete-TestDialog $hwnd 6
  Assert-TestModel $hwnd 1
  Select-TestModel $hwnd 0
  Assert-TestModel $hwnd 0
  Select-TestModel $hwnd 1
  Complete-TestDialog $hwnd 6
  Assert-TestModel $hwnd 1
  # No connected MCP or credentials. Reject persistent opt-in, then allow one run.
  Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,112)) 245
  Complete-TestDialog $hwnd 7
  Assert-ConfirmationMode $hwnd 110
  Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,111)) 245
  Complete-TestDialog $hwnd 6
  Assert-ConfirmationMode $hwnd 111
  Stop-TestApp $hwnd
} finally { if (!$gui.HasExited) { $gui.Kill() } }

# Temporary consent expires on restart. Persistent consent survives until revoked.
foreach ($expected in 110,112) {
  $gui = Start-TestApp $false
  try {
    $hwnd = Wait-TestWindow
    Assert-TestModel $hwnd 0
    Assert-ConfirmationMode $hwnd $expected
    $next = $expected -eq 110 ? 112 : 110
    Send-TestMessage ([DesktopTest]::GetDlgItem($hwnd,$next)) 245
    if ($next -eq 112) { Complete-TestDialog $hwnd 6 }
    Assert-ConfirmationMode $hwnd $next
    Stop-TestApp $hwnd
  } finally { if (!$gui.HasExited) { $gui.Kill() } }
}

# Reuse only the synthetic portable profile. Exercise the real registration
# prompt before any MCP process exists. Never send keys to the foreground.
if ($portable) {
  $fixture = '{"mcpServers":{"other":{"type":"stdio","command":"fixture.exe","args":["keep"]}}}'
  Set-Content -LiteralPath $mcpFile -Value $fixture -Encoding utf8NoBOM
  $gui = Start-TestApp $false
  try {
    $hwnd = Wait-TestWindow
    Complete-TestDialog $hwnd 6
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
# Simulate a prior desktop release with two overlaid source files. Only the
# old test client uses a fixture transport. The installed asset is the real
# freshly built GUI with its normal launcher, paths and offline self-check.
if ($portable) {
  $build = (Resolve-Path -LiteralPath '.\WorkBuddy Proxy.exe').Path
  $versionFile = (Resolve-Path './internal/buildinfo/version.go').Path
  $clientFile = (Resolve-Path './internal/update/release.go').Path
  $oldVersion = Join-Path $profileDir 'version.go'
  $offline = Join-Path $profileDir 'client.go'
  $overlayPath = Join-Path $profileDir 'overlay.json'
  'package buildinfo; const Version = "v0.0.1"' | Set-Content -LiteralPath $oldVersion -Encoding utf8NoBOM
  (Get-Content $clientFile -Raw).Replace('func transport()', 'func liveTransport()') |
    Set-Content -LiteralPath $offline -Encoding utf8NoBOM
  $replace = @{}
  $replace[$clientFile] = $offline
  $replace[$versionFile] = $oldVersion
  $replace[(Join-Path $pwd 'internal/update/fixture.go')] = (Resolve-Path './internal/update/testdata/github.go').Path
  @{Replace=$replace} | ConvertTo-Json | Set-Content -LiteralPath $overlayPath -Encoding utf8NoBOM
  go build -overlay "$overlayPath" -trimpath -buildvcs=false -ldflags="-s -w -H=windowsgui -X main.desktopBuild=1" -o "$exe" .
  if ($LASTEXITCODE -ne 0) { throw 'Could not build isolated update fixture' }
  $env:TEST_DESKTOP_VERSION = $health.version
  $env:TEST_DESKTOP_BUILD = $build
  $beforeUpdate = (Get-FileHash -LiteralPath $mcpFile).Hash
  $gui = Start-TestApp $false
  try {
    $hwnd = Wait-TestWindow
    $button = [DesktopTest]::GetDlgItem($hwnd,109)
    Send-TestMessage $button 245
    Complete-TestDialog $hwnd 7
    Start-Sleep -Milliseconds 500
    if ($gui.HasExited -or (Get-FileHash $exe).Hash -eq (Get-FileHash $build).Hash) { throw 'Declining update must not replace the app' }
    Send-TestMessage $button 245
    Complete-TestDialog $hwnd 6
    if (!$gui.WaitForExit(40000) -or $gui.ExitCode -ne 0) { throw 'App did not exit for update' }
    $limit = (Get-Date).AddSeconds(20)
    do {
      Start-Sleep -Milliseconds 250
      $nextApp = @(Get-Process -Name 'WorkBuddy-Proxy-x64' -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe -and $_.MainWindowHandle -ne 0 })
      if ((Get-Date) -gt $limit) { throw 'New desktop did not come back' }
    } until ($nextApp.Count -eq 1)
    $gui = $nextApp[0]
    $hwnd = Wait-TestWindow
    $after = Invoke-RestMethod 'http://127.0.0.1:8765/healthz' -NoProxy -TimeoutSec 4
    if ($after.version -ne $health.version -or (Get-FileHash $exe).Hash -ne (Get-FileHash $build).Hash -or
        (Get-FileHash -LiteralPath $mcpFile).Hash -ne $beforeUpdate) { throw 'Unexpected desktop upgrade result' }
    Assert-ConfirmationMode $hwnd 110
    Stop-TestApp $hwnd
  } finally { if (!$gui.HasExited) { $gui.Kill() } }
}
