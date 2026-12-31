#!/usr/bin/env python3
"""apk-mirror.py - the Alpine 3.25 package mirror W52's tests use (W52-S01).

Fills ~/.cache/burrow-apk/v3.25/{main,community}/x86_64/ with Alpine's own
signed APKINDEX.tar.gz for each repository and the packages listed in
scripts/apk-mirror.lock, each checked against its pinned sha256, laid out
as Alpine's CDN lays them out, so tests/smoke/apk-mirror.py can serve the
cache as a repository and apk checks Alpine's signatures as usual (the
mirror has no key of its own). A file already cached with the right sha256
is never fetched again; --offline fails instead of reaching the network.

--relock takes the current versions: it fetches today's indexes, resolves
user/apk/packages.txt with every dependency and the pinned image's own
packages (`apk add --simulate` into an empty root, in the image pinned as
alpine325 in scripts/pod-images.py, with the host's podman or docker and no
network), fetches each package and rewrites the lock. Alpine's stable
branch keeps only a package's newest build (PIT-213): once a lock is
written, the cache is the source of truth; copy it between machines.

--extend does the same with the indexes that are pinned already: packages.txt
gains a name and no other version moves (W60-S04). It works for as long as
Alpine still has the pinned builds of what is new.

Never writes outside the cache directory and the lock (with --relock).
Usage: scripts/apk-mirror.py [--cache DIR] [--offline] [--relock | --extend] [--print-image]
Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S01).
"""
import argparse
import concurrent.futures
import hashlib
import importlib.util
import io
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request

BRANCH = 'v3.25'
ARCH = 'x86_64'
REPOS = ('main', 'community')
CDN = os.environ.get('APK_CDN', 'https://dl-cdn.alpinelinux.org/alpine')
TOP = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LOCK = os.path.join(TOP, 'scripts', 'apk-mirror.lock')
PACKAGES = os.path.join(TOP, 'user', 'apk', 'packages.txt')
SHA = re.compile(r'^[0-9a-f]{64}$')
INSTALLING = re.compile(r'^\( *\d+/\d+\) Installing (\S+) \((\S+)\)')


class MirrorError(Exception):
    pass


def image_ref():
    """The pinned image, by its amd64 manifest digest (scripts/pod-images.py)."""
    spec = importlib.util.spec_from_file_location('pod_images', os.path.join(TOP, 'scripts', 'pod-images.py'))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    repo, _, digest = mod.IMAGES['alpine325']
    return 'docker.io/%s@%s' % (repo, digest)


def parse_lock(text):
    """The lock's image, {repo: index sha256} and [(repo, name, version, sha256)]."""
    image, indexes, pkgs = None, {}, []
    for n, raw in enumerate(text.splitlines(), 1):
        f = raw.split('#', 1)[0].split()
        if not f:
            continue
        if f[0] == 'image' and len(f) == 2:
            image = f[1]
        elif f[0] == 'index' and len(f) == 3 and f[1] in REPOS and SHA.match(f[2]):
            indexes[f[1]] = f[2]
        elif f[0] == 'pkg' and len(f) == 5 and f[1] in REPOS and SHA.match(f[4]):
            pkgs.append((f[1], f[2], f[3], f[4]))
        else:
            raise MirrorError('lock line %d: want "index <repo> <sha256>" or '
                              '"pkg <repo> <name> <version> <sha256>", got %r' % (n, raw))
    if sorted(indexes) != sorted(REPOS):
        raise MirrorError('lock: want an index line for each of %s' % ', '.join(REPOS))
    return image, indexes, pkgs


def render_lock(image, indexes, pkgs):
    out = ['# apk-mirror.lock - Alpine %s %s, written by `make apk-mirror RELOCK=1`' % (BRANCH, ARCH),
           '# (scripts/apk-mirror.py) from user/apk/packages.txt. Never edit by hand;',
           '# a relock is followed by `make alpine-census` (PIT-213).',
           'image %s' % image]
    out += ['index %s %s' % (r, indexes[r]) for r in REPOS]
    out += ['pkg %s %s %s %s' % p for p in sorted(pkgs, key=lambda p: (p[1], p[0]))]
    return '\n'.join(out) + '\n'


def rel_path(repo, name):
    return '/'.join((BRANCH, repo, ARCH, name))


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, 'rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def fetch(base, cache, rel, want):
    """Make cache/rel hold the file whose sha256 is want (None: any); its sha256.
    base None means offline: a missing file is an error."""
    dest = os.path.join(cache, *rel.split('/'))
    if os.path.exists(dest) and (want is None or sha256_file(dest) == want):
        return want or sha256_file(dest), False
    if base is None:
        raise MirrorError('%s is not cached (offline)' % rel)
    try:
        data = urllib.request.urlopen('%s/%s' % (base, rel), timeout=120).read()
    except OSError as e:
        raise MirrorError('%s: %s' % (rel, e))
    got = hashlib.sha256(data).hexdigest()
    if want is not None and got != want:
        raise MirrorError('%s is sha256 %s, not the locked %s' % (rel, got, want))
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    with open(dest + '.part', 'wb') as f:
        f.write(data)
    os.replace(dest + '.part', dest)
    return got, True


def fill(cache, lock_text, base):
    """Fetch every locked file that is not cached; (fetched, cached) counts."""
    _, indexes, pkgs = parse_lock(lock_text)
    wanted = [(rel_path(r, 'APKINDEX.tar.gz'), s) for r, s in indexes.items()]
    wanted += [(rel_path(r, '%s-%s.apk' % (n, v)), s) for r, n, v, s in pkgs]
    with concurrent.futures.ThreadPoolExecutor(8) as pool:  # Alpine's CDN serves one file per request
        fetched = sum(new for _, new in pool.map(lambda w: fetch(base, cache, *w), wanted))
    return fetched, len(wanted) - fetched


def parse_index(data):
    """{(name, version)} from an APKINDEX.tar.gz's APKINDEX member."""
    with tarfile.open(fileobj=io.BytesIO(data), mode='r:gz') as t:
        text = t.extractfile('APKINDEX').read().decode('utf-8', 'replace')
    out = set()
    for block in text.split('\n\n'):
        fields = dict(l.split(':', 1) for l in block.splitlines() if len(l) > 2 and l[1] == ':')
        if 'P' in fields and 'V' in fields:
            out.add((fields['P'], fields['V']))
    return out


def read_names(path):
    names = []
    for raw in open(path, encoding='utf-8'):
        names += raw.split('#', 1)[0].split()
    return names


def engine():
    for e in (os.environ.get('APK_ENGINE'), 'podman', 'docker'):
        if e and shutil.which(e):
            return e
    raise MirrorError('--relock needs podman or docker on the host (TOOLCHAIN_SETUP.md)')


RESOLVE = r'''set -e
mkdir -p /tmp/r/etc/apk
cp -R /etc/apk/keys /tmp/r/etc/apk/
apk add -q --root /tmp/r --initdb --arch x86_64 --no-cache --repositories-file /dev/null
apk add --simulate --root /tmp/r --no-cache --repositories-file /dev/null \
  -X /idx/main -X /idx/community $(apk info -q) "$@"
'''


def resolve(eng, image, idxdir, names):
    """[(name, version)] that apk installs for names into an empty root."""
    subprocess.run([eng, 'pull', '-q', image], check=True, stdout=subprocess.DEVNULL)
    # label=disable: SELinux (Fedora) refuses a container a host directory it
    # did not label; the bind is read-only and the container has no network
    # (BUG-0257). Docker accepts the option too.
    run = subprocess.run([eng, 'run', '--rm', '--network', 'none', '--security-opt', 'label=disable',
                          '-v', idxdir + ':/idx:ro',
                          image, 'sh', '-c', RESOLVE, 'resolve'] + names, capture_output=True, text=True)
    if run.returncode != 0:
        raise MirrorError('apk could not resolve the packages:\n' + run.stdout + run.stderr)
    out = run.stdout
    pairs = [m.groups() for m in map(INSTALLING.match, out.splitlines()) if m]
    if not pairs:
        raise MirrorError('apk resolved nothing:\n' + out)
    return pairs


def relock(cache, pinned):
    image, eng, indexes, avail, pkgs = image_ref(), engine(), {}, {}, []
    with tempfile.TemporaryDirectory(prefix='burrow-apk-relock.') as tmp:
        for r in REPOS:
            if pinned:
                with open(os.path.join(cache, *rel_path(r, 'APKINDEX.tar.gz').split('/')), 'rb') as f:
                    data = f.read()
                if hashlib.sha256(data).hexdigest() != pinned[r]:
                    raise MirrorError('the cached index of %s is not the locked one' % r)
            else:
                data = urllib.request.urlopen('%s/%s' % (CDN, rel_path(r, 'APKINDEX.tar.gz')), timeout=120).read()
            indexes[r], avail[r] = hashlib.sha256(data).hexdigest(), parse_index(data)
            os.makedirs(os.path.join(tmp, r, ARCH))
            with open(os.path.join(tmp, r, ARCH, 'APKINDEX.tar.gz'), 'wb') as f:
                f.write(data)
            dest = os.path.join(cache, *rel_path(r, 'APKINDEX.tar.gz').split('/'))
            os.makedirs(os.path.dirname(dest), exist_ok=True)
            shutil.copyfile(os.path.join(tmp, r, ARCH, 'APKINDEX.tar.gz'), dest)
        for name, ver in resolve(eng, image, tmp, read_names(PACKAGES)):
            repo = next((r for r in REPOS if (name, ver) in avail[r]), None)
            if repo is None:
                raise MirrorError('%s-%s is in no index' % (name, ver))
            sha, _ = fetch(CDN, cache, rel_path(repo, '%s-%s.apk' % (name, ver)), None)
            pkgs.append((repo, name, ver, sha))
    with open(LOCK, 'w', newline='\n') as f:
        f.write(render_lock(image, indexes, pkgs))
    print('apk-mirror: relocked %d packages against %s' % (len(pkgs), image))


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument('--cache', default=os.path.expanduser('~/.cache/burrow-apk'))
    ap.add_argument('--offline', action='store_true', help='fail on a file that is not cached')
    ap.add_argument('--relock', action='store_true', help='resolve packages.txt again and rewrite the lock')
    ap.add_argument('--extend', action='store_true', help='the same with the pinned indexes: only new names')
    ap.add_argument('--print-image', action='store_true', help='print the pinned image and exit')
    a = ap.parse_args()
    try:
        if a.print_image:
            return print(image_ref())
        if a.relock or a.extend:
            relock(a.cache, parse_lock(open(LOCK, encoding='utf-8').read())[1] if a.extend else None)
        fetched, cached = fill(a.cache, open(LOCK, encoding='utf-8').read(), None if a.offline else CDN)
    except (MirrorError, OSError, subprocess.CalledProcessError) as e:
        sys.exit('APK MIRROR FAIL: %s' % e)
    print('apk-mirror: %s: %d fetched, %d cached' % (a.cache, fetched, cached))


if __name__ == '__main__':
    main()
