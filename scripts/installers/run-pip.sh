#!/bin/sh
# Inside python:3 container: pip-install the prebuilt wrapper wheel (stamped 9.9.9) and run it against the mock release.
set -u
python -m venv /tmp/v && /tmp/v/bin/pip install -q --no-index /wheel/*.whl 2>&1 | grep -v notice
PASS=0; FAIL=0
ok() { PASS=$((PASS+1)); echo "  PASS  $1"; }
bad() { FAIL=$((FAIL+1)); echo "  FAIL  $1 -- $2"; }

out=$(timeout 30 /tmp/v/bin/fpm version 2>&1); rc=$?
[ $rc -eq 0 ] && [ "$out" = "fpm 9.9.9" ] || [ "$(echo "$out" | tail -1)" = "fpm 9.9.9" ] && ok "pip-installed fpm downloads, verifies and runs (no recursion)" || bad "pip run" "rc=$rc out=$out"
n=0; for p in /proc/[0-9]*; do tr "\\0" " " < "$p/cmdline" 2>/dev/null | grep -q "bin/fpm" && n=$((n+1)); done; [ "$n" -eq 0 ] && ok "no runaway processes" || bad "procs" "$n"
out=$(timeout 30 /tmp/v/bin/fpm version 2>&1)
[ "$(echo "$out" | tail -1)" = "fpm 9.9.9" ] && ok "second run uses cached binary" || bad "cached" "$out"
FPM_RELEASE_BASE_URL=http://127.0.0.1:1 rm -rf /tmp/v/lib/python*/site-packages/fpm_pkg/bin /root/.cache/fpm-cli
out=$(FPM_RELEASE_BASE_URL=http://127.0.0.1:1 timeout 30 /tmp/v/bin/fpm version 2>&1); rc=$?
[ $rc -eq 1 ] && echo "$out" | grep -q "could not obtain" && ok "offline first run fails cleanly" || bad "offline" "rc=$rc out=$out"
echo "RESULT pass=$PASS fail=$FAIL"; [ $FAIL -eq 0 ]
