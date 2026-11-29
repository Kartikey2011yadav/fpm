import hashlib
import http.server
import io
import os
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))
import fpm_pkg  # noqa: E402

VERSION = "9.9.9"


def fake_release(binary_body: bytes, bad_checksum=False):
    os_name, arch = fpm_pkg.get_platform()
    asset = fpm_pkg.asset_name(VERSION, os_name, arch)
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tf:
        info = tarfile.TarInfo("fpm")
        info.size = len(binary_body)
        info.mode = 0o755
        tf.addfile(info, io.BytesIO(binary_body))
    archive = buf.getvalue()
    digest = "0" * 64 if bad_checksum else hashlib.sha256(archive).hexdigest()
    return {
        f"/v{VERSION}/{asset}": archive,
        f"/v{VERSION}/checksums.txt": f"{digest}  {asset}\n".encode(),
    }


class Server:
    def __init__(self, files):
        class H(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                body = files.get(self.path)
                if body is None:
                    self.send_response(404); self.end_headers(); return
                self.send_response(200); self.end_headers(); self.wfile.write(body)

            def log_message(self, *a):
                pass

        self.httpd = http.server.HTTPServer(("127.0.0.1", 0), H)
        self.url = f"http://127.0.0.1:{self.httpd.server_port}"
        threading.Thread(target=self.httpd.serve_forever, daemon=True).start()

    def close(self):
        self.httpd.shutdown()
        self.httpd.server_close()


@unittest.skipIf(sys.platform == "win32", "shell-script fake binary")
class WrapperTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.cache = os.path.join(self.tmp, "cache")
        self.env = dict(os.environ, XDG_CACHE_HOME=self.cache, HOME=self.tmp)
        self.env.pop(fpm_pkg.GUARD_ENV, None)

    def run_wrapper(self, base_url, *args):
        code = (
            "import sys, fpm_pkg; fpm_pkg.__version__ = %r; "
            "fpm_pkg.binary_dirs = lambda: [%r]; sys.argv = ['fpm'] + %r; fpm_pkg.main()"
            % (VERSION, os.path.join(self.cache, "bin"), list(args))
        )
        env = dict(self.env, FPM_RELEASE_BASE_URL=base_url, PYTHONPATH=os.path.join(os.path.dirname(__file__), ".."))
        return subprocess.run([sys.executable, "-c", code], env=env, capture_output=True, text=True, timeout=30)

    def test_downloads_verifies_and_execs_without_recursion(self):
        srv = Server(fake_release(b"#!/bin/sh\necho fake-fpm \"$@\"\n"))
        try:
            r = self.run_wrapper(srv.url, "version", "--x")
        finally:
            srv.close()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(r.stdout.strip(), "fake-fpm version --x")

    def test_second_run_uses_cache_without_network(self):
        srv = Server(fake_release(b"#!/bin/sh\necho cached\n"))
        try:
            self.assertEqual(self.run_wrapper(srv.url).returncode, 0)
        finally:
            srv.close()
        r = self.run_wrapper("http://127.0.0.1:1")  # server gone
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(r.stdout.strip(), "cached")

    def test_checksum_mismatch_refuses(self):
        srv = Server(fake_release(b"#!/bin/sh\necho evil\n", bad_checksum=True))
        try:
            r = self.run_wrapper(srv.url)
        finally:
            srv.close()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("checksum mismatch", r.stderr)
        self.assertNotIn("evil", r.stdout)
        self.assertFalse(os.path.exists(os.path.join(self.cache, "bin", "fpm")))

    def test_reentry_guard(self):
        self.env[fpm_pkg.GUARD_ENV] = "1"
        r = self.run_wrapper("http://127.0.0.1:1")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("recursively", r.stderr)

    def test_download_failure_is_clean(self):
        srv = Server({})
        try:
            r = self.run_wrapper(srv.url)
        finally:
            srv.close()
        self.assertEqual(r.returncode, 1)
        self.assertIn("could not obtain the fpm binary", r.stderr)

    def test_binary_dirs_never_include_scripts_dir(self):
        scripts = os.path.dirname(sys.executable)
        self.assertNotIn(scripts, fpm_pkg.binary_dirs())


class UnitTest(unittest.TestCase):
    def test_asset_name(self):
        self.assertEqual(fpm_pkg.asset_name("1.2.3", "linux", "amd64"), "fpm-1.2.3-linux-amd64.tar.gz")
        self.assertEqual(fpm_pkg.asset_name("1.2.3", "windows", "arm64"), "fpm-1.2.3-windows-arm64.zip")

    def test_parse_checksum(self):
        self.assertEqual(fpm_pkg.parse_checksum("AB  a.tar.gz\ncd  b.zip\n", "b.zip"), "cd")
        with self.assertRaises(RuntimeError):
            fpm_pkg.parse_checksum("ab  a.tar.gz\n", "missing")


if __name__ == "__main__":
    unittest.main()
