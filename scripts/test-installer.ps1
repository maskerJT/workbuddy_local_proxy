# Use a disposable runner account, never an existing end-user installation.
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'This integration test runs in GitHub Actions.' }
$ErrorActionPreference = 'Stop'
$source = Get-Content -LiteralPath ./install.ps1 -Raw
# Avoid touching an actual desktop even when the runner has one.
$testDesktop = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($testDesktop)
$link = Join-Path $testDesktop 'WorkBuddy Local Proxy.lnk'
$source = $source.Replace("[Environment]::GetFolderPath('DesktopDirectory')", '$testDesktop')
$setup = [ScriptBlock]::Create($source)
$bin = Join-Path $env:LOCALAPPDATA 'Programs\WorkBuddyLocalProxy\bin'
$gui = Join-Path $bin 'WorkBuddy Proxy.exe'
$receipt = Join-Path (Split-Path -Parent $bin) '.owns-shortcut'
$shell = New-Object -ComObject WScript.Shell
function Assert-DesktopApp {
  # PE optional header + 68 bytes is the subsystem for both PE32 and PE32+.
  $bytes = [IO.File]::ReadAllBytes($gui)
  $pe = [BitConverter]::ToInt32($bytes, 60)
  if ([BitConverter]::ToUInt32($bytes, $pe) -ne 0x4550 -or [BitConverter]::ToUInt16($bytes, $pe + 24 + 68) -ne 2) {
    throw 'Expected a Windows GUI executable'
  }
  $shortcut = $shell.CreateShortcut($link)
  if ($shortcut.TargetPath -ne $gui -or $shortcut.Arguments -or $shortcut.WorkingDirectory -ne $bin) {
    throw 'Unexpected desktop shortcut target, arguments or working directory'
  }
}
$pathBefore = [Environment]::GetEnvironmentVariable('Path','User')
$processBefore = $env:Path
if ((Test-Path -LiteralPath $bin) -or (Get-Command wbproxy -ErrorAction SilentlyContinue)) {
  throw 'Test needs a clean runner'
}
& $setup
Assert-DesktopApp
$initialHash = (Get-FileHash -LiteralPath $link).Hash
$launcher = (Get-Command wbproxy -ErrorAction Stop).Source
if ($launcher -ne (Join-Path $bin 'wbproxy.exe')) { throw 'Command resolution failed' }
$desktop = Join-Path $bin 'workbuddy-local-proxy.exe'
if ((Get-FileHash $launcher).Hash -ne (Get-FileHash $desktop).Hash) { throw 'The two entry points diverged' }
if ((wbproxy | Out-String) -notmatch 'image-config') { throw 'Running wbproxy without arguments must print help' }
$version = wbproxy version
if ($LASTEXITCODE -ne 0 -or $version -notmatch 'WorkBuddy Local Proxy v[0-9]') { throw 'Version command failed' }
wbproxy check
if ($LASTEXITCODE -ne 0) { throw 'Self-check failed' }
$cfg = wbproxy image-config | Out-String | ConvertFrom-Json
if ($cfg.mcpServers.'openai-images'.command -ne $launcher -or $cfg.mcpServers.'openai-images'.args[0] -ne '-image-mcp') { throw 'Bad MCP path' }
$pathAfter = [Environment]::GetEnvironmentVariable('Path','User')
if (($pathAfter -split ';') -notcontains $bin) { throw 'Missing persistent PATH' }
& $setup
if ((Get-FileHash -LiteralPath $link).Hash -ne $initialHash) { throw 'Repeat install rewrote the link' }
if ([Environment]::GetEnvironmentVariable('Path','User') -cne $pathAfter -or @($env:Path -split ';' | Where-Object { $_ -eq $bin }).Count -ne 1) {
  throw 'A repeat installation duplicated PATH'
}
# Reproduce the v0.2.0 directory layout with the old command shim.
# Only its filename matters. Never run an installer from an untrusted URL.
$legacy = Join-Path $bin 'wbproxy.cmd'
[IO.File]::Delete($launcher)
[IO.File]::Delete($gui)
[IO.File]::Delete($link)
[IO.File]::Delete($receipt)
[IO.File]::WriteAllText($legacy, '@exit /b 2')
& $setup
Assert-DesktopApp
if ([IO.File]::Exists($legacy) -or (wbproxy version) -ne $version -or (& $desktop -version) -ne $version) {
  throw 'Upgrade broke the CLI or the old connector path'
}
if ([Environment]::GetEnvironmentVariable('Path','User') -cne $pathAfter) { throw 'Upgrade duplicated PATH' }
$requests = @(
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}'
  '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
)
# Exercise both native pipelines. Windows PowerShell 5.1 may still emit
# a leading UTF-8 BOM, while PowerShell 7 sends unprefixed JSON Lines.
$OutputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = $OutputEncoding
foreach ($entry in @($desktop, $launcher)) {
  $responses = @($requests | & $entry -image-mcp)
  if ($LASTEXITCODE -ne 0 -or $responses.Count -ne 2) { throw 'Unexpected MCP response count or exit status' }
  $hello = $responses[0] | ConvertFrom-Json
  $list = $responses[1] | ConvertFrom-Json
  if ($hello.result.protocolVersion -ne '2025-06-18' -or $list.result.tools.Count -ne 2 -or $list.result.tools[1].name -ne 'gemini_generate_image' -or $list.result.tools[0].name -ne 'openai_generate_image') {
    throw "MCP discovery failed after upgrade. Init error $($hello.error.code), list error $($list.error.code)"
  }
}
# Uninstall must leave all entry points intact while a user is running chat.
$process = Start-Process -FilePath $launcher -ArgumentList 'start','--no-browser','--port','18766' -PassThru -NoNewWindow
try {
  Start-Sleep -Seconds 1
  if ($process.HasExited) { throw 'Native start command failed' }
  try {
    & $setup -Uninstall
    throw 'Uninstall allowed while running'
  } catch {
    if ($_.Exception.Message -notmatch 'Close the installed proxy') { throw }
  }
  foreach ($file in @($desktop, $launcher, $gui, $link)) {
    if (-not [IO.File]::Exists($file)) { throw 'Partial uninstall' }
  }
} finally {
  if (-not $process.HasExited) { Stop-Process -InputObject $process -Force; $process.WaitForExit() }
}
$bad = [ScriptBlock]::Create(($source -replace '[0-9a-f]{64}', ('0' * 64)))
try {
  & $bad
  throw 'Altered checksum accepted'
} catch {
  if ($_.Exception.Message -notmatch 'SHA-256 mismatch') { throw }
}
if ((wbproxy version) -ne $version) { throw 'Failed install broke existing version' }
$sentinel = Join-Path $bin 'unrelated-file.txt'
[IO.File]::WriteAllText($sentinel, 'keep')
try {
  & $setup -Uninstall
  throw 'Unmanaged file was not protected'
} catch {
  if ($_.Exception.Message -notmatch 'Unexpected files') { throw }
}
if ([IO.File]::ReadAllText($sentinel) -ne 'keep') { throw 'Unrelated file changed' }
[IO.File]::Delete($sentinel)
& $setup -Uninstall
if ([IO.File]::Exists($link) -or [IO.File]::Exists($receipt)) { throw 'Owned shortcut not removed' }
if ((Test-Path -LiteralPath $bin) -or $env:Path -cne $processBefore -or [Environment]::GetEnvironmentVariable('Path','User') -cne $pathBefore) {
  throw 'CLI uninstall did not restore PATH and remove the installation'
}

# A name collision must leave the CLI usable and the existing file untouched.
[IO.File]::WriteAllText($link, 'keep')
& $setup
if ((wbproxy version) -ne $version -or [IO.File]::Exists($receipt) -or [IO.File]::ReadAllText($link) -cne 'keep') {
  throw 'Installer took ownership of an unrelated desktop file'
}
[IO.File]::Delete($link)
& $setup
Assert-DesktopApp
$custom = $shell.CreateShortcut($link)
$custom.Description = 'User customization'
$custom.Save()
$editedHash = (Get-FileHash -LiteralPath $link).Hash
& $setup
& $setup -Uninstall
if ((Get-FileHash -LiteralPath $link).Hash -ne $editedHash -or [IO.File]::Exists($receipt)) {
  throw 'Customized shortcut was changed or removed'
}
[IO.File]::Delete($link)
[IO.Directory]::Delete($testDesktop)
