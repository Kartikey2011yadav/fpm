#!/bin/sh
# Runs inside a container. Expects: FPM_RELEASE_BASE_URL, FPM_API_URL, /install.sh
# Prints PASS/FAIL per case; exits non-zero if any case fails.
PASS=0; FAIL=0
ok()   { PASS=$((PASS+1)); echo "  PASS  $1"; }
bad()  { FAIL=$((FAIL+1)); echo "  FAIL  $1  -- $2"; }
reset() { rm -rf /usr/local/bin/fpm "$HOME/.local/bin/fpm" /opt/fpmtest "$HOME/.profile" "$HOME/.bashrc" "$HOME/.zshrc" 2>/dev/null; }
export HOME="${HOME:-/root}"; export NO_COLOR=1
unset FPM_INSTALL_DIR FPM_VERSION

# 1: express, non-interactive
reset
out=$(sh /install.sh --yes 2>&1); rc=$?
v=$(/usr/local/bin/fpm version 2>&1)
[ $rc -eq 0 ] && [ "$v" = "fpm 9.9.9" ] && ok "express --yes installs latest (9.9.9) to /usr/local/bin" || bad "express --yes" "rc=$rc v=$v out=$out"

# 2: piped (curl | sh form), stdin is a pipe
reset
out=$(cat /install.sh | sh -s -- --yes 2>&1); rc=$?
[ $rc -eq 0 ] && [ -x /usr/local/bin/fpm ] && ok "piped install (cat | sh) works" || bad "piped install" "rc=$rc out=$out"

# 3: pinned version via flag and via env
reset
sh /install.sh --yes --version 9.9.8 >/dev/null 2>&1
v=$(/usr/local/bin/fpm version 2>&1)
[ "$v" = "fpm 9.9.8" ] && ok "--version 9.9.8 pins version" || bad "--version" "got $v"
reset
FPM_VERSION=v9.9.8 sh /install.sh --yes >/dev/null 2>&1
v=$(/usr/local/bin/fpm version 2>&1)
[ "$v" = "fpm 9.9.8" ] && ok "FPM_VERSION=v9.9.8 pins version" || bad "FPM_VERSION" "got $v"

# 4: custom bin dir + PATH profile edit, idempotent re-run
reset
export SHELL=/bin/bash; touch "$HOME/.bashrc"
sh /install.sh --yes --bin-dir /opt/fpmtest/bin >/dev/null 2>&1
n1=$(grep -c "/opt/fpmtest/bin" "$HOME/.bashrc")
sh /install.sh --yes --bin-dir /opt/fpmtest/bin >/dev/null 2>&1
n2=$(grep -c "/opt/fpmtest/bin" "$HOME/.bashrc")
[ -x /opt/fpmtest/bin/fpm ] && [ "$n1" = 1 ] && [ "$n2" = 1 ] && ok "custom --bin-dir; PATH line added once (idempotent)" || bad "bin-dir/path" "exists? n1=$n1 n2=$n2"

# 5: --no-modify-path leaves profile alone
reset; touch "$HOME/.bashrc"
sh /install.sh --yes --bin-dir /opt/fpmtest/bin --no-modify-path >/dev/null 2>&1
grep -q fpmtest "$HOME/.bashrc" && bad "--no-modify-path" "profile modified" || ok "--no-modify-path does not edit profile"

# 6: FPM_INSTALL_DIR env
reset
FPM_INSTALL_DIR=/opt/fpmtest/envbin sh /install.sh --yes >/dev/null 2>&1
[ -x /opt/fpmtest/envbin/fpm ] && ok "FPM_INSTALL_DIR honoured" || bad "FPM_INSTALL_DIR" "missing binary"

# 7: tampered checksum must abort and install nothing
reset
out=$(sh /install.sh --yes --version 9.9.7 2>&1); rc=$?
if [ $rc -ne 0 ] && [ ! -e /usr/local/bin/fpm ] && echo "$out" | grep -qi "checksum mismatch"; then ok "checksum mismatch aborts, nothing installed"; else bad "tamper" "rc=$rc out=$out"; fi

# 8: missing version -> clear download failure
reset
out=$(sh /install.sh --yes --version 0.0.1 2>&1); rc=$?
[ $rc -ne 0 ] && echo "$out" | grep -qi "download failed" && ok "unknown version fails with clear message" || bad "404" "rc=$rc out=$out"

# 9: API unreachable and no version -> clear failure
reset
out=$(FPM_API_URL=http://127.0.0.1:1/none sh /install.sh --yes 2>&1); rc=$?
[ $rc -ne 0 ] && echo "$out" | grep -qi "latest version" && ok "unreachable API fails with clear message" || bad "api down" "rc=$rc out=$out"

# 10: self update from mock (older -> latest), and corrupt-archive safety
reset
sh /install.sh --yes --version 9.9.8 >/dev/null 2>&1
out=$(/usr/local/bin/fpm self update 2>&1); rc=$?
v=$(/usr/local/bin/fpm version 2>&1)
[ $rc -eq 0 ] && [ "$v" = "fpm 9.9.9" ] && ok "fpm self update 9.9.8 -> 9.9.9 (extracts archive, binary still runs)" || bad "self update" "rc=$rc v=$v out=$out"
out=$(/usr/local/bin/fpm self update --version 9.9.7 2>&1); rc=$?
v=$(/usr/local/bin/fpm version 2>&1)
[ $rc -ne 0 ] && [ "$v" = "fpm 9.9.9" ] && ok "self update with bad checksum keeps working binary" || bad "self update tamper" "rc=$rc v=$v"

# 11: end-to-end smoke of the installed binary
reset
sh /install.sh --yes >/dev/null 2>&1
if command -v python3 >/dev/null 2>&1; then
    d=$(mktemp -d); (cd "$d" && /usr/local/bin/fpm venv .venv >/dev/null 2>&1 && [ -f .venv/pyvenv.cfg ]) && ok "installed fpm can create a venv" || bad "venv smoke" "failed"
else
    echo "  SKIP  venv smoke (no python3 in image)"
fi

# 12: wizard flags forwarded through install.sh; features + custom dirs take effect
reset; rm -rf /root/.config/fpm /root/.local/share/fpm "$HOME/.config/fpm" /tmp/fpm-c /tmp/fpm-d
out=$(sh /install.sh --yes --cache-dir /tmp/fpm-c --data-dir /tmp/fpm-d --no-features vcs,audit 2>&1); rc=$?
F=/usr/local/bin/fpm
feat=$($F features list 2>&1); cfg=$($F config show 2>&1); denied=$($F snapshot list 2>&1); drc=$?
if [ $rc -eq 0 ] && echo "$feat" | grep -q "\[ \] vcs" && echo "$feat" | grep -q "\[x\] tools" \
   && echo "$cfg" | grep -q "/tmp/fpm-c" && echo "$cfg" | grep -q "/tmp/fpm-d" && [ -d /tmp/fpm-c ] && [ -d /tmp/fpm-d ] \
   && [ $drc -ne 0 ] && echo "$denied" | grep -q "fpm features enable vcs"; then
    ok "installer flags: custom cache/data honoured, vcs+audit disabled with helpful message"
else bad "wizard flags" "rc=$rc feat=$feat cfg=$cfg denied=$denied"; fi
$F --help 2>&1 | grep -qE "^  (snapshot|audit) " && bad "help lists disabled" "snapshot/audit still in --help" || ok "disabled commands are absent from --help"
$F features enable vcs >/dev/null 2>&1; $F --help 2>&1 | grep -qE "^  snapshot " && ok "features enable vcs brings snapshot back" || bad "enable" "snapshot missing"

# 13: interactive Advanced wizard in a real pty under `cat install.sh | sh` (stdin is a pipe)
if command -v python3 >/dev/null 2>&1; then
    reset; rm -rf "$HOME/.config/fpm" /tmp/fpm-c2
    out=$(python3 /pty-drive.py 'cat /install.sh | sh -s -- --bin-dir /usr/local/bin' \
        'Installation type=>2' 'Cache directory=>/tmp/fpm-c2' 'Data directory=>' 'Python installs directory=>' \
        'Config directory=>' 'Tool executables directory=>' 'shared package cache=>n' 'Extra CA certificate bundle=>' \
        'Toggle numbers=>2,3' 'Toggle numbers=>' 'Apply these settings=>y' 2>&1); rc=$?
    feat=$(/usr/local/bin/fpm features list 2>&1)
    if [ $rc -eq 0 ] && echo "$feat" | grep -q "\[ \] vcs" && echo "$feat" | grep -q "\[ \] tools" && echo "$feat" | grep -q "\[x\] audit" \
       && /usr/local/bin/fpm config show 2>&1 | grep -q "/tmp/fpm-c2"; then
        ok "interactive Advanced wizard via pty works under curl|sh (tty re-attached)"
    else bad "interactive wizard" "rc=$rc out=$out feat=$feat"; fi
    reset; rm -rf "$HOME/.config/fpm"
    out=$(python3 /pty-drive.py 'cat /install.sh | sh' 'Installation type=>1' 'Apply these settings=>' 2>&1); rc=$?
    [ $rc -eq 0 ] && /usr/local/bin/fpm features list 2>&1 | grep -q "\[x\] vcs" && ok "interactive Express: two Enters and done" || bad "interactive express" "rc=$rc out=$out"
else
    echo "  SKIP  interactive wizard (no python3 in image)"
fi

# 14: --yes with no tty never blocks and installs recommended set
reset; rm -rf "$HOME/.config/fpm"
timeout 60 sh /install.sh --yes </dev/null >/dev/null 2>&1; rc=$?
[ $rc -eq 0 ] && /usr/local/bin/fpm features list 2>&1 | grep -q "\[x\] vcs" && ok "no-tty install does not hang and applies Express" || bad "no-tty" "rc=$rc"

echo "RESULT pass=$PASS fail=$FAIL"
[ $FAIL -eq 0 ]
