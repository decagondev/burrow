#!/usr/bin/env python3
"""nuget-feed.py - a static NuGet v3 feed on the host (W48-S01): serves the
.nupkg files scripts/nuget-packages.sh collected (and any other .nupkg in
the directory) the way nuget.org does for a restore: GET /v3/index.json is
the service index, naming only a PackageBaseAddress under <base-url>;
GET /v3-flatcontainer/<id>/index.json lists a package's versions;
GET /v3-flatcontainer/<id>/<version>/<id>.<version>.nupkg is the package
and .../<id>.nuspec its manifest. Ids and versions are lower case in URLs,
as NuGet asks; each package's own are read from its .nuspec. Anything else
is 404, which a restore takes as "not here". Logs one line per request.
Listens on 127.0.0.1 only, reads only <dir>, never writes.
Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S01).

Usage: nuget-feed.py <port> <dir> <base-url>
       (base-url as the client reaches it, e.g. http://10.0.2.2:<port>)
"""
import http.server
import json
import os
import re
import sys
import zipfile


def nuspec(path):
    """The .nuspec text inside a .nupkg."""
    with zipfile.ZipFile(path) as z:
        name = next(n for n in z.namelist() if n.endswith('.nuspec') and '/' not in n)
        return z.read(name)


def packages(root):
    """{id-lower: {version-lower: path}} of the packages in root."""
    out = {}
    for f in sorted(os.listdir(root)):
        if not f.endswith('.nupkg'):
            continue
        path = os.path.join(root, f)
        text = nuspec(path).decode('utf-8', 'replace')
        pid = re.search(r'<id>\s*([^<]+?)\s*</id>', text).group(1)
        ver = re.search(r'<version>\s*([^<]+?)\s*</version>', text).group(1)
        out.setdefault(pid.lower(), {})[ver.lower()] = path
    return out


def main():
    port, root, base = int(sys.argv[1]), sys.argv[2], sys.argv[3].rstrip('/')
    pkgs = packages(root)
    index = json.dumps({'version': '3.0.0', 'resources': [
        {'@id': base + '/v3-flatcontainer/', '@type': 'PackageBaseAddress/3.0.0'}]}).encode()

    class Handler(http.server.BaseHTTPRequestHandler):
        def send(self, body, kind):
            self.send_response(200)
            self.send_header('Content-Type', kind)
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            if self.command == 'GET':
                self.wfile.write(body)

        def do_GET(self):
            parts = self.path.split('?')[0].strip('/').split('/')
            if parts == ['v3', 'index.json']:
                return self.send(index, 'application/json')
            if len(parts) >= 3 and parts[0] == 'v3-flatcontainer':
                versions = pkgs.get(parts[1].lower(), {})
                if len(parts) == 3 and parts[2] == 'index.json' and versions:
                    return self.send(json.dumps({'versions': sorted(versions)}).encode(), 'application/json')
                if len(parts) == 4 and parts[2].lower() in versions:
                    path = versions[parts[2].lower()]
                    if parts[3].endswith('.nupkg'):
                        with open(path, 'rb') as f:
                            return self.send(f.read(), 'application/octet-stream')
                    if parts[3].endswith('.nuspec'):
                        return self.send(nuspec(path), 'application/xml')
            self.send_error(404)

        do_HEAD = do_GET

        def log_message(self, fmt, *args):
            sys.stderr.write('nuget-feed: %s\n' % (fmt % args))

    print('nuget-feed: %d packages on port %d' % (len(pkgs), port), flush=True)
    http.server.ThreadingHTTPServer(('127.0.0.1', port), Handler).serve_forever()


if __name__ == '__main__':
    main()
