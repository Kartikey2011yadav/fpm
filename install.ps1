# fpm installer for Windows (PowerShell 5.1+ / 7+)
#
#   irm https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install.ps1 | iex
#
# Options are environment variables (so they work with `| iex`):
#   $env:FPM_INSTALL_DIR       binary directory (default: %LOCALAPPDATA%\fpm\bin)
#   $env:FPM_VERSION           version to install, e.g. 0.3.0 (default: latest)
#   $env:FPM_RELEASE_BASE_URL  mirror of <base>/v<version>/<asset> (default: GitHub releases)
#   $env:FPM_API_URL           URL returning {"tag_name": "vX.Y.Z"} (default: GitHub API)
#   $env:FPM_NO_MODIFY_PATH=1  do not edit the user PATH
#   $env:FPM_INSECURE_SKIP_VERIFY=1  skip checksum verification (not recommended)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"   # Invoke-WebRequest is much faster without the progress bar

$Repo = "Kartikey2011yadav/fpm"
$BaseUrl = if ($env:FPM_RELEASE_BASE_URL) { $env:FPM_RELEASE_BASE_URL.TrimEnd('/') } else { "https://github.com/$Repo/releases/download" }
$ApiUrl = if ($env:FPM_API_URL) { $env:FPM_API_URL } else { "https://api.github.com/repos/$Repo/releases/latest" }

function Fail([string]$Message) {
    Write-Host "  x $Message" -ForegroundColor Red
    throw $Message
}

function Install-Fpm {
    if ($PSVersionTable.PSVersion.Major -lt 5) { Fail "PowerShell 5.1 or newer is required." }
    # Windows PowerShell 5.1 defaults to TLS 1.0/1.1 on some systems; GitHub needs 1.2.
    try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch {}

    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
    if (-not [Environment]::Is64BitOperatingSystem) { Fail "32-bit systems are not supported." }

    $installDir = if ($env:FPM_INSTALL_DIR) { $env:FPM_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "fpm\bin" }

    Write-Host ""
    Write-Host "  fpm - Fast Package Manager for Python  (windows-$arch)" -ForegroundColor Cyan
    Write-Host ""

    $version = $env:FPM_VERSION
    if (-not $version) {
        Write-Host "  Looking up latest version..." -ForegroundColor Blue
        try {
            $release = Invoke-RestMethod -Uri $ApiUrl -Headers @{ "User-Agent" = "fpm-installer" }
        } catch {
            Fail "Could not look up the latest version from $ApiUrl ($($_.Exception.Message)). Set `$env:FPM_VERSION to skip."
        }
        $version = $release.tag_name
    }
    $version = $version -replace "^v", ""
    if (-not $version) { Fail "Could not determine the version to install." }

    $asset = "fpm-$version-windows-$arch.zip"
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("fpm-install-" + [IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $tmp -Force | Out-Null

    try {
        $zipPath = Join-Path $tmp $asset
        Write-Host "  Downloading fpm $version ($asset)..." -ForegroundColor Blue
        try {
            Invoke-WebRequest -Uri "$BaseUrl/v$version/$asset" -OutFile $zipPath -UseBasicParsing
        } catch {
            Fail "Download failed: $BaseUrl/v$version/$asset ($($_.Exception.Message))"
        }

        if ($env:FPM_INSECURE_SKIP_VERIFY -eq "1") {
            Write-Host "  Skipping checksum verification (FPM_INSECURE_SKIP_VERIFY=1)" -ForegroundColor Yellow
        } else {
            try {
                $sumFile = Join-Path $tmp "checksums.txt"
                Invoke-WebRequest -Uri "$BaseUrl/v$version/checksums.txt" -OutFile $sumFile -UseBasicParsing
            } catch {
                Fail "Could not download checksums.txt; refusing to install an unverified binary."
            }
            $expected = $null
            foreach ($line in Get-Content $sumFile) {
                $parts = $line -split "\s+"
                if ($parts.Count -ge 2 -and $parts[1].TrimStart('*') -eq $asset) { $expected = $parts[0].ToLower(); break }
            }
            if (-not $expected) { Fail "No checksum listed for $asset." }
            $actual = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash.ToLower()
            if ($actual -ne $expected) { Fail "Checksum mismatch for $asset (expected $expected, got $actual)." }
            Write-Host "  Integrity verified (SHA256)" -ForegroundColor Green
        }

        $extract = Join-Path $tmp "x"
        Expand-Archive -Path $zipPath -DestinationPath $extract -Force
        $exe = Get-ChildItem -Path $extract -Recurse -Filter "fpm.exe" | Select-Object -First 1
        if (-not $exe) { Fail "Archive did not contain fpm.exe." }

        New-Item -ItemType Directory -Path $installDir -Force | Out-Null
        $dest = Join-Path $installDir "fpm.exe"
        if (Test-Path $dest) {
            # A running fpm.exe cannot be overwritten but can be renamed.
            $old = "$dest.old"
            Remove-Item $old -Force -ErrorAction SilentlyContinue
            Move-Item -Path $dest -Destination $old -Force
        }
        Copy-Item -Path $exe.FullName -Destination $dest -Force
        Write-Host "  Installed $dest" -ForegroundColor Green
    } finally {
        Remove-Item -Path $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    # PATH (user scope), matched on whole entries
    $userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
    $entries = @()
    if ($userPath) { $entries = $userPath -split ";" | Where-Object { $_ } }
    $onPath = $entries | Where-Object { $_.TrimEnd('\') -ieq $installDir.TrimEnd('\') }
    if ($env:FPM_NO_MODIFY_PATH -eq "1") {
        Write-Host "  $installDir is not on PATH; add it yourself." -ForegroundColor Yellow
    } elseif (-not $onPath) {
        [Environment]::SetEnvironmentVariable("PATH", (($installDir) + ";" + ($entries -join ";")).TrimEnd(';'), "User")
        $env:PATH = "$installDir;$env:PATH"
        Write-Host "  Added $installDir to your user PATH" -ForegroundColor Green
    } else {
        Write-Host "  $installDir already on PATH" -ForegroundColor Green
    }

    # Hand over to the setup wizard when this fpm has one.
    $hasSetup = $false
    $prevEap = $ErrorActionPreference
    try {
        $ErrorActionPreference = "Continue"   # PS 5.1 turns native stderr into terminating errors under "Stop"
        & $dest setup --help *> $null
        $hasSetup = ($LASTEXITCODE -eq 0)
    } catch { $hasSetup = $false } finally { $ErrorActionPreference = $prevEap }
    if ($hasSetup) {
        $setupArgs = @("setup", "--from-installer")
        if ([Console]::IsInputRedirected -or $env:FPM_NONINTERACTIVE -eq "1") { $setupArgs += "--yes" }
        if ($env:FPM_NO_MODIFY_PATH -eq "1") { $setupArgs += "--no-modify-path" }
        & $dest @setupArgs
        if ($LASTEXITCODE -ne 0) { Write-Host "  fpm setup did not complete; run 'fpm setup' later." -ForegroundColor Yellow }
    }

    Write-Host ""
    Write-Host "  fpm is ready: $(& $dest version)" -ForegroundColor Green
    Write-Host "  Try:  fpm init myproject; cd myproject; fpm install requests"
    Write-Host "  Open a new terminal if 'fpm' is not found." -ForegroundColor DarkGray
    Write-Host ""
}

Install-Fpm
