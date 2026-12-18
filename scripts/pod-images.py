#!/usr/bin/env python3
"""pod-images.py - the container images W41's tests pull (W41-S01), fetched
once from Docker Hub by their pinned amd64 manifest digests into
~/.cache/burrow-pod/images/<name>/: manifest.json (the bytes whose sha256 is
the digest) and blobs/sha256/<hex> (the config and every layer, each checked
against its digest). tests/smoke/oci-registry.py serves them to podman, so
no test reaches the internet. Never writes outside that directory.

Usage: scripts/pod-images.py [cache-dir]
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01), WAVE-52-alpine-containers.md (S01).
"""
import hashlib
import json
import os
import sys
import urllib.request

# name: (repository on Docker Hub, tag it was taken from, amd64 manifest digest)
IMAGES = {
    'alpine': ('library/alpine', '3.22', 'sha256:9db2934886712d877c932e07249c75a59e6ca27adfbccc05261987a17bef2d63'),
    # W52-S01: Alpine's packages in a container (burrow-apk); 3.22 stays for W41's smokes
    'alpine325': ('library/alpine', '3.25', 'sha256:4982316723c1242097cdb63f1362899011d8f95168da8a619a774453b7d9e1c1'),
    'busybox': ('library/busybox', '1.37', 'sha256:66a6306db78bf2dbf3487f293aa8d6990d8e506fdffab9cc43fe422becf886e4'),
    'python': ('library/python', '3.13-alpine', 'sha256:d76f585fb0d5107dd47143da5e61554fd9cae656a30f3470f815cb8475769b6a'),
    'nginx': ('library/nginx', '1.29-alpine', 'sha256:3bcf852aed06467cf075c6105892e4d5a6ebbbafa0ce22d35062db9e90ddef4c'),
}
ACCEPT = 'application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'


def get(repo, path, token):
    req = urllib.request.Request('https://registry-1.docker.io/v2/%s/%s' % (repo, path),
                                 headers={'Authorization': 'Bearer ' + token, 'Accept': ACCEPT})
    return urllib.request.urlopen(req).read()


def checked(data, digest, what):
    got = 'sha256:' + hashlib.sha256(data).hexdigest()
    if got != digest:
        sys.exit('pod-images: %s is %s, not the pinned %s' % (what, got, digest))
    return data


def fetch(cache, name, repo, digest):
    d = os.path.join(cache, name)
    blobs = os.path.join(d, 'blobs', 'sha256')
    mpath = os.path.join(d, 'manifest.json')
    if os.path.exists(mpath) and 'sha256:' + hashlib.sha256(open(mpath, 'rb').read()).hexdigest() == digest:
        manifest = json.load(open(mpath))
        if all(os.path.exists(os.path.join(blobs, b['digest'].split(':')[1]))
               for b in [manifest['config']] + manifest['layers']):
            print('pod-images: %s cached' % name)
            return
    token = json.load(urllib.request.urlopen(
        'https://auth.docker.io/token?service=registry.docker.io&scope=repository:%s:pull' % repo))['token']
    raw = checked(get(repo, 'manifests/' + digest, token), digest, name + "'s manifest")
    manifest = json.loads(raw)
    os.makedirs(blobs, exist_ok=True)
    for b in [manifest['config']] + manifest['layers']:
        out = os.path.join(blobs, b['digest'].split(':')[1])
        if not os.path.exists(out):
            data = checked(get(repo, 'blobs/' + b['digest'], token), b['digest'], name + ' blob')
            with open(out + '.part', 'wb') as f:
                f.write(data)
            os.rename(out + '.part', out)
    with open(mpath, 'wb') as f:
        f.write(raw)
    print('pod-images: %s %s (%d layers)' % (name, digest[:19], len(manifest['layers'])))


def main():
    cache = sys.argv[1] if len(sys.argv) > 1 else os.path.expanduser('~/.cache/burrow-pod/images')
    for name, (repo, _, digest) in IMAGES.items():
        fetch(cache, name, repo, digest)


if __name__ == '__main__':
    main()
