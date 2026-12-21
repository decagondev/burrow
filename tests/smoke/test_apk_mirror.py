#!/usr/bin/env python3
"""test_apk_mirror.py - host tests of W52-S01's package mirror: the lock's
parser (scripts/apk-mirror.py), its checked fetches against the server
(tests/smoke/apk-mirror.py) on a local port, and the server's answers (a
missing file, a directory and a path out of the root are 404; HEAD has no
body). Needs only python3; never touches the network or ~/.cache (every
file lives in a temporary directory it removes).

Usage: python3 tests/smoke/test_apk_mirror.py   (make apk-tests, in test-unit)
Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S01).
"""
import hashlib
import importlib.util
import io
import os
import tarfile
import tempfile
import threading
import unittest
import urllib.error
import urllib.request

TOP = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))


def load(name, rel):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOP, rel))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


mirror = load('apk_mirror', 'scripts/apk-mirror.py')
server = load('apk_mirror_server', 'tests/smoke/apk-mirror.py')
A, B = 'a' * 64, 'b' * 64


def sha(data):
    return hashlib.sha256(data).hexdigest()


class LockTest(unittest.TestCase):
    def test_parse(self):
        image, idx, pkgs = mirror.parse_lock('# c\nimage x@sha256:1\nindex main %s\nindex community %s\n'
                                             'pkg main musl 1.2.6-r7 %s  # libc\n' % (A, B, A))
        self.assertEqual(image, 'x@sha256:1')
        self.assertEqual(idx, {'main': A, 'community': B})
        self.assertEqual(pkgs, [('main', 'musl', '1.2.6-r7', A)])

    def test_bad_lines(self):
        for bad in ('pkg main musl 1.0 %s' % A[:63], 'pkg testing x 1.0 %s' % A, 'pkg main x %s' % A, 'other'):
            with self.assertRaises(mirror.MirrorError, msg=bad):
                mirror.parse_lock('index main %s\nindex community %s\n%s\n' % (A, B, bad))

    def test_needs_both_indexes(self):
        with self.assertRaises(mirror.MirrorError):
            mirror.parse_lock('index main %s\n' % A)

    def test_round_trip(self):
        pkgs = [('community', 'mc', '4.8.33-r3', B), ('main', 'musl', '1.2.6-r7', A)]
        text = mirror.render_lock('img', {'main': A, 'community': B}, pkgs)
        self.assertEqual(mirror.parse_lock(text), ('img', {'main': A, 'community': B}, pkgs))

    def test_bug_0257_resolve_needs_no_selinux_label(self):
        # BUG-0257: on Fedora, SELinux kept the relock's container from
        # reading the bound index directory, and every package was "no such
        # package"; the run must turn labelling off.
        calls = []

        class Done:
            returncode, stdout, stderr = 0, '(1/1) Installing musl (1.2.6-r7)\n', ''

        real = mirror.subprocess.run
        mirror.subprocess.run = lambda args, **kw: calls.append(args) or Done()
        try:
            self.assertEqual(mirror.resolve('podman', 'img', '/idx', ['musl']), [('musl', '1.2.6-r7')])
        finally:
            mirror.subprocess.run = real
        run = calls[-1]
        self.assertIn('label=disable', run)
        self.assertEqual(run[run.index('label=disable') - 1], '--security-opt')
        with open(os.path.join(TOP, 'tests/regression/census-alpine.sh'), encoding='utf-8') as f:
            self.assertIn('--security-opt label=disable', f.read())

    def test_installing_lines(self):  # apk pads the counter: "( 2/38)" was missed once
        for line, want in (('( 2/38) Installing musl (1.2.6-r7)', ('musl', '1.2.6-r7')),
                           ('(120/266) Installing qterminal (2.4.0-r0)', ('qterminal', '2.4.0-r0'))):
            self.assertEqual(mirror.INSTALLING.match(line).groups(), want)
        self.assertIsNone(mirror.INSTALLING.match('OK: 23.5 MiB in 38 packages'))

    def test_parse_index(self):
        text = b'C:Q1x\nP:musl\nV:1.2.6-r7\nA:x86_64\n\nP:mc\nV:4.8.33-r3\n\n'
        buf, ti = io.BytesIO(), tarfile.TarInfo('APKINDEX')
        ti.size = len(text)
        with tarfile.open(fileobj=buf, mode='w:gz') as t:
            t.addfile(ti, io.BytesIO(text))
        self.assertEqual(mirror.parse_index(buf.getvalue()), {('musl', '1.2.6-r7'), ('mc', '4.8.33-r3')})


class ServerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = os.path.join(self.tmp.name, 'root')
        os.makedirs(os.path.join(self.root, 'v3.25', 'main', 'x86_64'))
        self.files = {mirror.rel_path('main', 'APKINDEX.tar.gz'): b'index', mirror.rel_path('main', 'mc-1-r0.apk'): b'mc'}
        for rel, data in self.files.items():
            with open(os.path.join(self.root, *rel.split('/')), 'wb') as f:
                f.write(data)
        with open(os.path.join(self.tmp.name, 'secret'), 'wb') as f:
            f.write(b'outside')
        self.srv = server.serve(0, self.root)
        self.base = 'http://127.0.0.1:%d' % self.srv.server_address[1]
        threading.Thread(target=self.srv.serve_forever, daemon=True).start()

    def tearDown(self):
        self.srv.shutdown()
        self.srv.server_close()
        self.tmp.cleanup()

    def status(self, path, method='GET'):
        try:
            r = urllib.request.urlopen(urllib.request.Request(self.base + path, method=method))
            return r.status, r.read(), r.headers.get('Content-Length')
        except urllib.error.HTTPError as e:
            return e.code, b'', None

    def test_get_and_head(self):
        self.assertEqual(self.status('/v3.25/main/x86_64/mc-1-r0.apk')[:2], (200, b'mc'))
        self.assertEqual(self.status('/v3.25/main/x86_64/mc-1-r0.apk', 'HEAD'), (200, b'', '2'))

    def test_not_found(self):
        for p in ('/v3.25/main/x86_64/none.apk', '/v3.25/main', '/', '/../secret', '/v3.25/%2e%2e/../secret'):
            self.assertEqual(self.status(p)[0], 404, p)

    def test_fill_checks_and_caches(self):
        cache = os.path.join(self.tmp.name, 'cache')
        lock = 'index main %s\nindex community %s\npkg main mc 1-r0 %s\n' % (sha(b'index'), A, sha(b'mc'))
        with self.assertRaises(mirror.MirrorError):  # community's index is not served
            mirror.fill(cache, lock, self.base)
        lock = lock.replace('index community %s' % A, 'index community %s' % sha(b'index'))
        os.makedirs(os.path.join(cache, 'v3.25', 'community', 'x86_64'))
        with open(os.path.join(cache, *mirror.rel_path('community', 'APKINDEX.tar.gz').split('/')), 'wb') as f:
            f.write(b'index')
        fetched, cached = mirror.fill(cache, lock, self.base)  # the first try may have cached some (in parallel)
        self.assertEqual((fetched + cached, cached >= 1), (3, True))
        self.assertEqual(mirror.fill(cache, lock, None), (0, 3))  # offline: all cached

    def test_bad_sha_leaves_nothing(self):
        cache = os.path.join(self.tmp.name, 'cache')
        rel = mirror.rel_path('main', 'mc-1-r0.apk')
        with self.assertRaises(mirror.MirrorError):
            mirror.fetch(self.base, cache, rel, A)
        self.assertFalse(os.path.exists(os.path.join(cache, *rel.split('/'))))
        with self.assertRaises(mirror.MirrorError):
            mirror.fetch(None, cache, rel, sha(b'mc'))  # offline and not cached


if __name__ == '__main__':
    unittest.main()
