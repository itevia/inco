# Installs inco on Windows from its GitHub releases, in PowerShell:
#
#   irm https://raw.githubusercontent.com/itevia/inco/main/install.ps1 | iex
#
# Variables:
#   INCO_VERSION      release to install, such as v0.1.0 (default: the latest)
#   INCO_INSTALL_DIR  folder of inco.exe (default: %LOCALAPPDATA%\Programs\inco)
#
# The archive is checked against the checksums.txt of the release before
# anything is installed. The folder is added to the user PATH. No
# administrator right is needed. The script never calls exit, so that it can
# run through iex without closing the terminal.

& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    # Windows PowerShell 5.1 may not enable TLS 1.2 by default.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = 'itevia/inco'
    # INCO_BASE_URL serves the release files from elsewhere, for tests only.
    $baseUrl = if ($env:INCO_BASE_URL) { $env:INCO_BASE_URL } else { "https://github.com/$repo/releases" }
    $version = if ($env:INCO_VERSION) { $env:INCO_VERSION } else { 'latest' }
    $installDir = if ($env:INCO_INSTALL_DIR) { $env:INCO_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\inco' }

    $osArch = $null
    try { $osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString() } catch { }
    if (-not $osArch) { $osArch = $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($osArch) {
        { $_ -in 'X64', 'AMD64' } { 'amd64' }
        { $_ -in 'Arm64', 'ARM64' } { 'arm64' }
        default { throw "inco install: unsupported architecture $osArch; inco is published for amd64 and arm64" }
    }

    $asset = "inco_windows_$arch.zip"
    $url = if ($version -eq 'latest') { "$baseUrl/latest/download" } else { "$baseUrl/download/$version" }
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("inco-install-" + [Guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Write-Host "Downloading $asset ($version)"
        $zip = Join-Path $tmp $asset
        $sums = Join-Path $tmp 'checksums.txt'
        foreach ($file in @(@{ Name = $asset; Path = $zip }, @{ Name = 'checksums.txt'; Path = $sums })) {
            try {
                Invoke-WebRequest -UseBasicParsing -Uri "$url/$($file.Name)" -OutFile $file.Path
            }
            catch {
                throw "inco install: cannot download $url/$($file.Name) ($($_.Exception.Message)); check that release $version exists and holds $($file.Name): https://github.com/$repo/releases"
            }
        }

        $line = Get-Content $sums | Where-Object { ($_ -split '\s+')[1] -eq $asset } | Select-Object -First 1
        if (-not $line) { throw "inco install: $asset is not listed in checksums.txt" }
        $expected = ($line -split '\s+')[0].ToLower()
        $actual = (Get-FileHash -Algorithm SHA256 -Path $zip).Hash.ToLower()
        if ($actual -ne $expected) { throw "inco install: checksum mismatch for ${asset}: nothing was installed" }

        $extracted = Join-Path $tmp 'extracted'
        Expand-Archive -Path $zip -DestinationPath $extracted -Force
        New-Item -ItemType Directory -Path $installDir -Force | Out-Null
        $exe = Join-Path $installDir 'inco.exe'
        Copy-Item -Path (Join-Path $extracted 'inco.exe') -Destination $exe -Force
        # Removes a mark of the web, if any, so that SmartScreen does not warn.
        Unblock-File -Path $exe

        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $entries = if ($userPath) { $userPath -split ';' } else { @() }
        if ($entries -notcontains $installDir) {
            $newPath = (@($entries | Where-Object { $_ }) + $installDir) -join ';'
            [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
            Write-Host "Added $installDir to your user PATH: open a new terminal to use inco."
        }
        if (($env:Path -split ';') -notcontains $installDir) { $env:Path = "$env:Path;$installDir" }

        Write-Host "Installed $(& $exe version) in $installDir"
    }
    finally {
        Remove-Item -Recurse -Force -Path $tmp -ErrorAction SilentlyContinue
    }
}
