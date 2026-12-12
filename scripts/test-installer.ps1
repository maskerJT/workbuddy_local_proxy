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
if ($launcher -ne (Join-Path $bin 'wbproxy.cmd')) { throw 'Command resolution failed' }
$version = wbproxy version
if ($LASTEXITCODE -ne 0 -or $version -notmatch 'WorkBuddy Local Proxy v[0-9]') { throw 'Version command failed' }
wbproxy check
if ($LASTEXITCODE -ne 0) { throw 'Self-check failed' }
$cfg = wbproxy image-config | Out-String | ConvertFrom-Json
if ($cfg.mcpServers.'openai-images'.command -ne (Join-Path $bin 'workbuddy-local-proxy.exe')) { throw 'Bad MCP path' }
$pathAfter = [Environment]::GetEnvironmentVariable('Path','User')
if (($pathAfter -split ';') -notcontains $bin) { throw 'Missing persistent PATH' }
& $setup
if ([Environment]::GetEnvironmentVariable('Path','User') -cne $pathAfter -or @($env:Path -split ';' | Where-Object { $_ -eq $bin }).Count -ne 1) {
  throw 'A repeat installation duplicated PATH'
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
