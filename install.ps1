# WorkBuddy Local Proxy - standalone Windows PowerShell 5.1 / PowerShell 7 installer.
# No admin, background services, credential access, model calls or policy changes.
# Release maintainers: pin the published tag and both ZIP digests together.
[CmdletBinding()]
param([switch]$Uninstall)

& {
    param([bool]$Remove)
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    if ($env:OS -ne 'Windows_NT' -or $PSVersionTable.PSVersion -lt [version]'5.1') {
        throw 'Use Windows PowerShell 5.1 or PowerShell 7 on Windows.'
    }

    $tag = 'v0.4.0'
    $hashes = @{
        amd64 = '0c55f13bc31f7a2cf91b575066656b7d7b3f829926156dafc1d0427a0fdb223b'
        arm64 = 'e3a62d397f3d33cd3e39079d9adeef318c1c0639a500be7d797527f92b685066'
    }

    $local = [Environment]::GetFolderPath('LocalApplicationData')
    if ([string]::IsNullOrEmpty($local)) { throw 'LocalAppData is unavailable.' }
    $root = Join-Path $local 'Programs\WorkBuddyLocalProxy'
    $bin = Join-Path $root 'bin'
    $ownership = 'maskerJT/workbuddy_local_proxy cli v1'
    $marker = '.wbproxy-install'
    $exe = 'workbuddy-local-proxy.exe'
    $cli = 'wbproxy.exe'
    $gui = 'WorkBuddy Proxy.exe'
    $package = @($exe, $cli, $gui, 'START-HERE.txt', 'LICENSE', 'Setup-Images.cmd', 'Start-with-proxy.cmd', 'Remove-Images-Key.cmd', $marker)
    # Only previous installations may contain the v0.2.0 batch launcher.
    $allowed = $package + 'wbproxy.cmd'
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

    function Assert-NotRunning {
        $paths = @((Join-Path $bin $exe), (Join-Path $bin $cli), (Join-Path $bin $gui))
        $active = Get-Process -Name 'workbuddy-local-proxy','wbproxy','WorkBuddy Proxy' -ErrorAction SilentlyContinue |
            Where-Object { $_.Path -in $paths }
        if ($active) { throw 'Close the installed proxy and its image connector first.' }
    }

    function Test-SamePackage([string]$Candidate) {
        if (-not $installed -or [IO.File]::Exists((Join-Path $bin 'wbproxy.cmd'))) { return $false }
        foreach ($name in $package) {
            $dest = Join-Path $bin $name
            if (-not [IO.File]::Exists($dest)) { return $false }
            if ((Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath (Join-Path $Candidate $name)).Hash) { return $false }
        }
        return $true
    }

    function Remove-ManagedDirectory([string]$Directory) {
        Assert-ManagedDirectory $Directory
        foreach ($name in $allowed) {
            [IO.File]::Delete((Join-Path $Directory $name))
        }
        [IO.Directory]::Delete($Directory, $false)
    }

    # Only remove the exact shortcut we created. A matching target alone is
    # insufficient: a user may have changed its arguments, icon or description.
    function Set-DesktopShortcut([bool]$Deleting) {
        $target = Join-Path $bin $gui
        $receipt = Join-Path $root '.owns-shortcut'
        try {
            $desktopDir = [Environment]::GetFolderPath('DesktopDirectory')
            if (-not [IO.Directory]::Exists($desktopDir)) { throw 'Desktop unavailable.' }
            $link = Join-Path $desktopDir 'WorkBuddy Local Proxy.lnk'
            $digest = $null
            if (Test-Path -LiteralPath $receipt) {
                $meta = Get-Item -LiteralPath $receipt -Force
                if ($meta.PSIsContainer -or ($meta.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Unexpected shortcut metadata.' }
                $lines = [IO.File]::ReadAllLines($receipt)
                if ($lines.Count -ne 3 -or $lines[0] -cne $ownership -or $lines[1] -ne $link -or $lines[2] -notmatch '^[a-f0-9]{64}$') {
                    throw 'Unexpected shortcut metadata.'
                }
                $digest = $lines[2]
            }
            if (Test-Path -LiteralPath $link) {
                $item = Get-Item -LiteralPath $link -Force
                $owned = $digest -and -not $item.PSIsContainer -and -not ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -and
                    (Get-FileHash -LiteralPath $link -Algorithm SHA256).Hash -eq $digest
                if (-not $Deleting) {
                    if (-not $owned) { throw 'Desktop shortcut name already in use.' }
                    Write-Host "Double-click: $link"
                    return
                }
                if ($owned) { [IO.File]::Delete($link) }
            }
            if ($digest) { [IO.File]::Delete($receipt) }
            if ($Deleting) { return }

            # Build in our staging directory and publish without overwriting.
            $tempLink = Join-Path $stage 'desktop.lnk'
            $shell = New-Object -ComObject WScript.Shell
            $shortcut = $shell.CreateShortcut($tempLink)
            $shortcut.TargetPath = $target
            $shortcut.WorkingDirectory = $bin
            $shortcut.Arguments = ''
            $shortcut.Save()
            $hash = (Get-FileHash -LiteralPath $tempLink -Algorithm SHA256).Hash
            $tempReceipt = Join-Path $stage 'receipt'
            [IO.File]::WriteAllLines($tempReceipt, [string[]]@($ownership, $link, $hash))
            [IO.File]::Copy($tempLink, $link)
            [IO.File]::Move($tempReceipt, $receipt)
            Write-Host "Double-click: $link"
        } catch {
            if ($Deleting) { Write-Warning 'Could not check or remove the desktop shortcut. Please review it manually.' }
            else { Write-Warning "Desktop shortcut unavailable or already in use. Double-click: $target" }
        }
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
                    $env:Path = (@($env:Path -split ';' | Where-Object { $_ -ne $bin }) -join ';')
                }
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
        if ($installed) { Assert-NotRunning; Remove-ManagedDirectory $bin }
        Set-LocalCommandPath $true
        Set-DesktopShortcut $true
        if ([IO.Directory]::Exists($root) -and @(Get-ChildItem -LiteralPath $root -Force).Count -eq 0) {
            [IO.Directory]::Delete($root, $false)
        }
        Write-Host 'App and CLI removed. Generated images, WorkBuddy settings and saved credentials were not changed.'
        return
    }
    $existing = Get-Command wbproxy -ErrorAction SilentlyContinue
    $launchers = @((Join-Path $bin 'wbproxy.cmd'), (Join-Path $bin $cli))
    if ($existing -and (-not $installed -or $existing.Source -notin $launchers)) {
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
        $app = Join-Path $files $exe
        # Both names execute the same program. Keep the original path for
        # existing WorkBuddy configurations, including already imported MCPs.
        $aliasPath = Join-Path $files $cli
        try { [void](New-Item -ItemType HardLink -Path $aliasPath -Target $app -ErrorAction Stop) }
        catch { [IO.File]::Copy($app, $aliasPath) }
        [IO.File]::WriteAllText((Join-Path $files $marker), $ownership)
        foreach ($item in $package) {
            if (-not [IO.File]::Exists((Join-Path $files $item))) { throw 'Release package is incomplete.' }
        }
        Assert-ManagedDirectory $files
        $version = & $app -version
        if ($LASTEXITCODE -ne 0 -or $version -ne "WorkBuddy Local Proxy $tag") { throw 'Unexpected binary version.' }
        & $aliasPath check | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Offline self-check failed.' }

        if (Test-SamePackage $files) {
            Set-LocalCommandPath $false
        } else {
            if ($installed) {
                Assert-NotRunning
                [IO.Directory]::Move($bin, $old)
            }
            try {
                [IO.Directory]::Move($files, $bin)
                Set-LocalCommandPath $false
            } catch {
                if ([IO.Directory]::Exists($bin) -and -not [IO.Directory]::Exists($files)) {
                    [IO.Directory]::Move($bin, $files)
                }
                if ($installed) { [IO.Directory]::Move($old, $bin) }
                throw
            }
            if ($installed) { Remove-ManagedDirectory $old }
        }
        Write-Host "Installed $version in $bin"
        Set-DesktopShortcut $false
        Write-Host 'For command-line options, run wbproxy help.'
    } finally {
        if ([IO.Directory]::Exists($stage)) { [IO.Directory]::Delete($stage, $true) }
    }
} $Uninstall.IsPresent
