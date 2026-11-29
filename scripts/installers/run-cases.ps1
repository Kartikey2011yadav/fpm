# Runs inside mcr.microsoft.com/powershell (Linux). Exercises install.ps1 against the mock release.
$global:pass = 0; $global:fail = 0
function Ok($m)  { $global:pass++; Write-Host "  PASS  $m" }
function Bad($m, $d) { $global:fail++; Write-Host "  FAIL  $m  -- $d" }
$env:NO_COLOR = "1"
$ps = "/install.ps1"
$dir = "/opt/fpmtest/bin"

function Reset-State { Remove-Item -Recurse -Force /opt/fpmtest -ErrorAction SilentlyContinue; Remove-Item Env:FPM_VERSION -ErrorAction SilentlyContinue }
function Run-Install { param($extraEnv = @{})
    $saved = @{}
    foreach ($k in $extraEnv.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k); Set-Item "Env:$k" $extraEnv[$k] }
    try { $out = & /opt/pwsh/pwsh -NoProfile -File $ps 2>&1 | Out-String; $rc = $LASTEXITCODE } finally { foreach ($k in $extraEnv.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) } }
    return @{ out = $out; rc = $rc }
}
$env:FPM_INSTALL_DIR = $dir
$env:FPM_NO_MODIFY_PATH = "1"

Reset-State
$r = Run-Install
$v = & "$dir/fpm.exe" version
if ($r.rc -eq 0 -and $v -eq "fpm 9.9.9") { Ok "install latest (9.9.9) from zip" } else { Bad "install latest" "rc=$($r.rc) v=$v out=$($r.out)" }

Reset-State
$r = Run-Install @{ FPM_VERSION = "v9.9.8" }
$v = & "$dir/fpm.exe" version
if ($v -eq "fpm 9.9.8") { Ok "FPM_VERSION=v9.9.8 pins version" } else { Bad "pin" "v=$v out=$($r.out)" }

Reset-State
$r = Run-Install @{ FPM_VERSION = "9.9.7" }
if ($r.rc -ne 0 -and -not (Test-Path "$dir/fpm.exe") -and $r.out -match "Checksum mismatch") { Ok "checksum mismatch aborts, nothing installed" } else { Bad "tamper" "rc=$($r.rc) out=$($r.out)" }

Reset-State
$r = Run-Install @{ FPM_VERSION = "0.0.1" }
if ($r.rc -ne 0 -and $r.out -match "Download failed") { Ok "unknown version fails clearly" } else { Bad "404" "rc=$($r.rc) out=$($r.out)" }

Reset-State
$r = Run-Install @{ FPM_API_URL = "http://127.0.0.1:1/none" }
if ($r.rc -ne 0 -and $r.out -match "latest version") { Ok "unreachable API fails clearly" } else { Bad "api down" "rc=$($r.rc) out=$($r.out)" }

# re-install over an existing binary (rename-aside path)
Reset-State
$env:FPM_VERSION = "9.9.8"
& /opt/pwsh/pwsh -NoProfile -File $ps *> $null
Remove-Item Env:FPM_VERSION
$out = & /opt/pwsh/pwsh -NoProfile -File $ps 2>&1 | Out-String
$v = & "$dir/fpm.exe" version
if ($v -eq "fpm 9.9.9" -and (Test-Path "$dir/fpm.exe.old")) { Ok "upgrade over existing fpm.exe (old kept aside)" } else { Bad "upgrade" "v=$v out=$out" }

Write-Host "RESULT pass=$($global:pass) fail=$($global:fail)"
exit ([int]($global:fail -gt 0))
