# WorkBuddy Local Proxy - standalone Windows PowerShell 5.1 / PowerShell 7 installer.
# No admin, background services, credential access, model calls or policy changes.
# Release maintainers: pin the published tag and both ZIP digests together.
[CmdletBinding()]
param([switch]$Uninstall)

& {
    param([bool]$Remove)
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    if ($env:OS -ne 'Windows_NT' -or $PSVersionTable.PSVersion.Major -lt 5) {
        throw 'Use Windows PowerShell 5.1 or PowerShell 7 on Windows.'
    }

    $tag = 'v0.2.0'
    $hashes = @{
        amd64 = '2165d7dd4f91361a792eb212e6912695ccae0b956ef316088a95484e6a9cade5'
        arm64 = 'dac4e2104e94d09dc83df4a5f596f450d4315fc4f90a776fe5dc1149ece6b10a'
    }
    $launcher = @'
@echo off
setlocal EnableExtensions DisableDelayedExpansion
if not "%~2"=="" goto usage_error
if "%~1"=="" goto help
if /i "%~1"=="help" goto help
if /i "%~1"=="status" goto status
if /i "%~1"=="start" goto run
if /i "%~1"=="proxy" goto proxy
if /i "%~1"=="images" goto images
if /i "%~1"=="image-config" goto image_config
if /i "%~1"=="remove-key" goto remove_key
if /i "%~1"=="check" goto check
if /i "%~1"=="version" goto version

:usage_error
echo Invalid command. Run wbproxy help. 1>&2
exit /b 2

:help
echo Usage: wbproxy COMMAND
echo   start         Start the local proxy in direct mode
echo   proxy         Start with a local HTTP proxy
echo   status        Open the status page on default port 8765
echo   images        Set up image generation and copy the MCP config
echo   image-config  Print the MCP config without a key
echo   remove-key    Remove the saved image key for this Windows user
echo   check         Run the offline self-test
echo   version       Show the installed version
echo   help          Show this help
echo.
echo Never pass an API key on the command line. To update, rerun the installer.
exit /b 0

:status
start "" "http://127.0.0.1:8765/"
exit /b

:run
"%~dp0workbuddy-local-proxy.exe"
exit /b

:proxy
"%~dp0workbuddy-local-proxy.exe" -use-proxy
exit /b

:images
"%~dp0workbuddy-local-proxy.exe" -setup-images
exit /b

:image_config
"%~dp0workbuddy-local-proxy.exe" -image-config
exit /b

:remove_key
"%~dp0workbuddy-local-proxy.exe" -remove-images-key
exit /b

:check
"%~dp0workbuddy-local-proxy.exe" -check
exit /b

:version
"%~dp0workbuddy-local-proxy.exe" -version
exit /b
'@
    $local = [Environment]::GetFolderPath('LocalApplicationData')
    if ([string]::IsNullOrEmpty($local)) { throw 'LocalAppData is unavailable.' }
    $root = Join-Path $local 'Programs\WorkBuddyLocalProxy'
    $bin = Join-Path $root 'bin'
    $ownership = 'maskerJT/workbuddy_local_proxy cli v1'
    $marker = '.wbproxy-install'
    $exe = 'workbuddy-local-proxy.exe'
    $allowed = @($exe, 'START-HERE.txt', 'LICENSE', 'Setup-Images.cmd', 'Start-with-proxy.cmd', 'Remove-Images-Key.cmd', 'wbproxy.cmd', $marker)
    $pathRecord = Join-Path $root '.owns-path'

    function Assert-ManagedDirectory([string]$Directory) {
        if (-not [IO.Directory]::Exists($Directory)) { throw 'Not an installed directory.' }
        $item = Get-Item -LiteralPath $Directory -Force
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Refusing a redirected installation folder.' }
        $stamp = Join-Path $Directory $marker
        if (-not [IO.File]::Exists($stamp) -or [IO.File]::ReadAllText($stamp) -ne $ownership) {
            throw "Unmanaged folder. Nothing was replaced: $Directory"
        }
        foreach ($entry in Get-ChildItem -LiteralPath $Directory -Force) {
            if ($entry.PSIsContainer -or ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $allowed -notcontains $entry.Name) {
                throw "Unexpected files in $Directory. Move your own files elsewhere first."
            }
        }
    }

    function Remove-ManagedDirectory([string]$Directory) {
        Assert-ManagedDirectory $Directory
        # A running EXE must fail before the launcher or marker is touched.
        foreach ($name in $allowed) {
            [IO.File]::Delete((Join-Path $Directory $name))
        }
        [IO.Directory]::Delete($Directory, $false)
    }

    function Set-LocalCommandPath([bool]$Deleting) {
        # Preserve any expandable tokens and registry value type in the user's PATH.
        $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
        try {
            $raw = $key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            if ($raw -isnot [string]) { throw 'Unsupported user PATH type.' }
            $kind = [Microsoft.Win32.RegistryValueKind]::ExpandString
            if ($key.GetValueNames() -contains 'Path') { $kind = $key.GetValueKind('Path') }
            $parts = @($raw -split ';')
            $changed = $false
            if ($Deleting) {
                if ([IO.File]::Exists($pathRecord) -and [IO.File]::ReadAllText($pathRecord) -eq $ownership) {
                    $new = (@($parts | Where-Object { $_ -ne $bin }) -join ';')
                    if ($new -cne $raw) { $key.SetValue('Path', $new, $kind); $changed = $true }
                    [IO.File]::Delete($pathRecord)
                }
                $env:Path = (@($env:Path -split ';' | Where-Object { $_ -ne $bin }) -join ';')
            } else {
                if ($parts -notcontains $bin) {
                    $new = if ($raw) { $raw + ';' + $bin } else { $bin }
                    if ($new.Length -ge 32767) { throw 'User PATH is too long.' }
                    [IO.File]::WriteAllText($pathRecord, $ownership)
                    $key.SetValue('Path', $new, $kind)
                    $changed = $true
                }
                if (($env:Path -split ';') -notcontains $bin) { $env:Path += ';' + $bin }
            }
        } finally { $key.Dispose() }
        if ($changed) {
            # Inform Explorer. The current PowerShell process already has the new path.
            try {
                if (-not ('WBProxy.EnvironmentUpdate' -as [type])) {
                    Add-Type -Namespace WBProxy -Name EnvironmentUpdate -MemberDefinition @'
[System.Runtime.InteropServices.DllImport("user32.dll", CharSet=System.Runtime.InteropServices.CharSet.Unicode)]
public static extern System.IntPtr SendMessageTimeout(System.IntPtr wnd, uint msg, System.UIntPtr w, string s, uint flags, uint timeout, out System.UIntPtr result);
'@
                }
                $result = [UIntPtr]::Zero
                [void][WBProxy.EnvironmentUpdate]::SendMessageTimeout([IntPtr]65535, 26, [UIntPtr]::Zero, 'Environment', 2, 1000, [ref]$result)
            } catch { Write-Warning 'Reopen your terminal or sign in again to refresh PATH.' }
        }
    }

    if (Test-Path -LiteralPath $root) {
        if ((Get-Item -LiteralPath $root -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Refusing a redirected install root.' }
    }
    if (Test-Path -LiteralPath $pathRecord) {
        $record = Get-Item -LiteralPath $pathRecord -Force
        if ($record.PSIsContainer -or ($record.Attributes -band [IO.FileAttributes]::ReparsePoint) -or [IO.File]::ReadAllText($pathRecord) -ne $ownership) {
            throw 'Unexpected installer metadata. No changes made.'
        }
    }
    $installed = Test-Path -LiteralPath $bin
    if ($installed) { Assert-ManagedDirectory $bin }
    if ($Remove) {
        if ($installed) { Remove-ManagedDirectory $bin }
        Set-LocalCommandPath $true
        if ([IO.Directory]::Exists($root) -and @(Get-ChildItem -LiteralPath $root -Force).Count -eq 0) {
            [IO.Directory]::Delete($root, $false)
        }
        Write-Host 'CLI removed. Generated images, WorkBuddy settings and saved credentials were not changed.'
        return
    }
    $existing = Get-Command wbproxy -ErrorAction SilentlyContinue
    if ($existing -and $existing.Source -ne (Join-Path $bin 'wbproxy.cmd')) {
        throw 'Another command named wbproxy exists. Resolve that conflict before installing.'
    }

    $native = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    if ($native -notin @('AMD64','ARM64')) { throw 'This build supports Windows x64 and ARM64 only.' }
    $arch = $native.ToLowerInvariant()
    $name = "workbuddy-local-proxy-windows-$arch.zip"
    $url = "https://github.com/maskerJT/workbuddy_local_proxy/releases/download/$tag/$name"
    [void][IO.Directory]::CreateDirectory($root)
    $stage = Join-Path $root ([guid]::NewGuid().ToString('N'))
    [void][IO.Directory]::CreateDirectory($stage)
    $zip = Join-Path $stage 'release.zip'
    $files = Join-Path $stage 'bin'
    $old = Join-Path $root ('previous-' + [guid]::NewGuid().ToString('N'))
    try {
        Write-Host "Downloading WorkBuddy Local Proxy $tag for $arch..."
        Invoke-WebRequest -Uri $url -UseBasicParsing -OutFile $zip -TimeoutSec 180
        if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $hashes[$arch]) {
            throw 'SHA-256 mismatch. Download rejected.'
        }
        Expand-Archive -LiteralPath $zip -DestinationPath $files
        [IO.File]::WriteAllText((Join-Path $files 'wbproxy.cmd'), ($launcher -replace '\r?\n', [Environment]::NewLine) + [Environment]::NewLine, [Text.Encoding]::ASCII)
        [IO.File]::WriteAllText((Join-Path $files $marker), $ownership)
        Assert-ManagedDirectory $files
        $app = Join-Path $files $exe
        $version = & $app -version
        if ($LASTEXITCODE -ne 0 -or $version -ne "WorkBuddy Local Proxy $tag") { throw 'Unexpected binary version.' }
        & $app -check | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Offline self-check failed.' }

        $same = $installed
        if ($same) {
            foreach ($file in $allowed) {
                $dest = Join-Path $bin $file
                if (-not [IO.File]::Exists($dest) -or (Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath (Join-Path $files $file)).Hash) {
                    $same = $false
                    break
                }
            }
        }
        if (-not $same) {
            if ($installed) {
                $running = Get-Process -Name 'workbuddy-local-proxy' -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq (Join-Path $bin $exe) }
                if ($running) { throw 'Close the installed proxy and its image connector before updating.' }
                [IO.Directory]::Move($bin, $old)
            }
            try { [IO.Directory]::Move($files, $bin) }
            catch {
                if ($installed) { [IO.Directory]::Move($old, $bin) }
                throw
            }
            if ($installed) { Remove-ManagedDirectory $old }
        }
        Set-LocalCommandPath $false
        Write-Host "Installed $version in $bin"
        Write-Host 'Next: wbproxy images  |  wbproxy start  |  wbproxy help'
    } finally {
        if ([IO.Directory]::Exists($stage)) { [IO.Directory]::Delete($stage, $true) }
    }
} $Uninstall.IsPresent
