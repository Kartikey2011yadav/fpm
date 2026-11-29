# Windows installer test (run on windows-latest or any Windows box with Go + Python).
# Builds a fake release (version 9.9.9) containing a real fpm.exe, serves it locally,
# and exercises install.ps1 under both Windows PowerShell 5.1 and PowerShell 7.
param([string]$Root = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path)
$ErrorActionPreference = "Stop"
$fail = 0
function Check($ok, $name, $detail = "") { if ($ok) { Write-Host "  PASS  $name" } else { Write-Host "  FAIL  $name -- $detail"; $script:fail++ } }

$work = Join-Path ([IO.Path]::GetTempPath()) ("fpm-wintest-" + [Guid]::NewGuid().ToString("N"))
$dl = Join-Path $work "dl"; New-Item -ItemType Directory -Path $dl -Force | Out-Null
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$module = "github.com/Kartikey2011yadav/fpm"

function New-Release($version, [switch]$BadChecksum) {
    $d = Join-Path $dl "v$version"; $stage = Join-Path $d "stage"
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    Push-Location $Root
    try {
        $env:GOOS = "windows"; $env:GOARCH = $arch; $env:CGO_ENABLED = "0"
        go build -ldflags "-s -w -X $module/internal/cli.Version=$version" -o (Join-Path $stage "fpm.exe") ./cmd/fpm
        if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    } finally { Pop-Location; Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue }
    $asset = "fpm-$version-windows-$arch.zip"
    Compress-Archive -Path (Join-Path $stage "fpm.exe") -DestinationPath (Join-Path $d $asset) -Force
    $hash = (Get-FileHash (Join-Path $d $asset) -Algorithm SHA256).Hash.ToLower()
    if ($BadChecksum) { $hash = "0" * 64 }
    "$hash  $asset" | Set-Content -Path (Join-Path $d "checksums.txt") -Encoding ascii
    Remove-Item $stage -Recurse -Force
}
New-Release "9.9.8"; New-Release "9.9.9"; New-Release "9.9.7" -BadChecksum
New-Item -ItemType Directory -Path (Join-Path $work "api") -Force | Out-Null
'{"tag_name":"v9.9.9"}' | Set-Content -Path (Join-Path $work "api\latest") -Encoding ascii

$port = 8765
$server = Start-Process python -ArgumentList "-m", "http.server", $port, "--bind", "127.0.0.1" -WorkingDirectory $work -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 3
$env:FPM_RELEASE_BASE_URL = "http://127.0.0.1:$port/dl"
$env:FPM_API_URL = "http://127.0.0.1:$port/api/latest"
$env:FPM_NO_MODIFY_PATH = "1"          # never touch the runner's real user PATH here

try {
    foreach ($shell in @("powershell", "pwsh")) {
        if (-not (Get-Command $shell -ErrorAction SilentlyContinue)) { Write-Host "  SKIP  $shell not available"; continue }
        Write-Host "== $shell"
        $bin = Join-Path $work "bin-$shell"
        $env:FPM_INSTALL_DIR = $bin
        $env:FPM_CONFIG_DIR = Join-Path $work "cfg-$shell"; $env:FPM_DATA_DIR = Join-Path $work "data-$shell"; $env:FPM_CACHE_DIR = Join-Path $work "cache-$shell"
        $env:FPM_NONINTERACTIVE = "1"

        Remove-Item Env:FPM_VERSION -ErrorAction SilentlyContinue
        & $shell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root "install.ps1") 2>&1 | Out-String | Set-Variable out
        $v = & (Join-Path $bin "fpm.exe") version
        Check ($v -eq "fpm 9.9.9") "${shell}: installs latest from zip and verifies checksum" "v=$v out=$out"
        Check (Test-Path (Join-Path $env:FPM_CONFIG_DIR "install-receipt.json")) "${shell}: setup wizard ran (receipt written)"

        $env:FPM_VERSION = "9.9.8"
        & $shell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root "install.ps1") *> $null
        Check ((& (Join-Path $bin "fpm.exe") version) -eq "fpm 9.9.8") "${shell}: downgrade to pinned 9.9.8 over existing exe"

        Remove-Item Env:FPM_VERSION
        & $shell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root "install.ps1") *> $null
        Check ((& (Join-Path $bin "fpm.exe") version) -eq "fpm 9.9.9") "${shell}: upgrade over existing exe (rename-aside)"

        $env:FPM_VERSION = "9.9.7"
        $before = & (Join-Path $bin "fpm.exe") version
        & $shell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root "install.ps1") 2>&1 | Out-String | Set-Variable out
        Check (($LASTEXITCODE -ne 0) -and ($out -match "Checksum mismatch") -and ((& (Join-Path $bin "fpm.exe") version) -eq $before)) "${shell}: checksum mismatch aborts and keeps working binary" $out
        Remove-Item Env:FPM_VERSION

        # fpm self update against the same mock (9.9.8 -> latest 9.9.9), replacing a running-capable exe
        $env:FPM_VERSION = "9.9.8"; & $shell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root "install.ps1") *> $null; Remove-Item Env:FPM_VERSION
        & (Join-Path $bin "fpm.exe") self update 2>&1 | Out-String | Set-Variable out
        Check ((& (Join-Path $bin "fpm.exe") version) -eq "fpm 9.9.9") "${shell}: fpm self update replaces the Windows binary" $out
    }
} finally {
    Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue
    Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
}
if ($fail -gt 0) { Write-Host "FAILED: $fail check(s)"; exit 1 }
Write-Host "ALL WINDOWS INSTALLER TESTS PASSED"
