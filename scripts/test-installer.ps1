# Use a disposable runner account, never an existing end-user installation.
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'This integration test runs in GitHub Actions.' }
$ErrorActionPreference = 'Stop'
$source = Get-Content -LiteralPath ./install.ps1 -Raw
$setup = [ScriptBlock]::Create($source)
$bin = Join-Path $env:LOCALAPPDATA 'Programs\WorkBuddyLocalProxy\bin'
$pathBefore = [Environment]::GetEnvironmentVariable('Path','User')
$processBefore = $env:Path
if ((Test-Path -LiteralPath $bin) -or (Get-Command wbproxy -ErrorAction SilentlyContinue)) {
  throw 'Test needs a clean runner'
}
& $setup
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
if ([Environment]::GetEnvironmentVariable('Path','User') -cne $pathAfter -or @($env:Path -split ';' | Where-Object { $_ -eq $bin }).Count -ne 1) {
  throw 'A repeat installation duplicated PATH'
}
# Reproduce the v0.2.0 directory layout with the old command shim.
# Only its filename matters. Never run an installer from an untrusted URL.
$legacy = Join-Path $bin 'wbproxy.cmd'
[IO.File]::Delete($launcher)
[IO.File]::WriteAllText($legacy, '@exit /b 2')
& $setup
if ([IO.File]::Exists($legacy) -or (wbproxy version) -ne $version -or (& $desktop -version) -ne $version) {
  throw 'Upgrade broke the CLI or the old connector path'
}
if ([Environment]::GetEnvironmentVariable('Path','User') -cne $pathAfter) { throw 'Upgrade duplicated PATH' }
$requests = @(
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}'
  '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
)
# Match the MCP host: JSON Lines encoded as UTF-8 without a leading BOM.
# Windows PowerShell and PowerShell 7 use different native pipe defaults.
$OutputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = $OutputEncoding
foreach ($entry in @($desktop, $launcher)) {
  $responses = @($requests | & $entry -image-mcp)
  if ($LASTEXITCODE -ne 0 -or $responses.Count -ne 2) { throw 'Unexpected MCP response count or exit status' }
  $hello = $responses[0] | ConvertFrom-Json
  $list = $responses[1] | ConvertFrom-Json
  if ($hello.result.protocolVersion -ne '2025-06-18' -or $list.result.tools.Count -ne 1 -or $list.result.tools[0].name -ne 'openai_generate_image') {
    throw "MCP discovery failed after upgrade. Init error $($hello.error.code), list error $($list.error.code)"
  }
}
# Uninstall must leave both binaries intact while a user is running chat.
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
  if (-not [IO.File]::Exists($desktop) -or -not [IO.File]::Exists($launcher)) { throw 'Partial uninstall' }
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
if ((Test-Path -LiteralPath $bin) -or $env:Path -cne $processBefore -or [Environment]::GetEnvironmentVariable('Path','User') -cne $pathBefore) {
  throw 'CLI uninstall did not restore PATH and remove the installation'
}
