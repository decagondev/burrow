// serve.js - a Node http server in Burrow that the host fetches from
// through hostfwd (W31-S04, make node-net-smoke): serves the files of a
// directory, logs "nodenet: GET <path> <status>" per request, and closes
// after the host asks for /nodenet-done (answered 404). Reads only below
// its directory; never writes. Docs: WAVE-31-node.md.
// Usage: node serve.js <port> <dir>
'use strict';
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');

const [port, dir] = process.argv.slice(2);
const root = path.resolve(dir);

const server = http.createServer((req, res) => {
  const name = path.join(root, path.normalize(decodeURIComponent(req.url)));
  let status = 404;
  if (name.startsWith(root + path.sep) && fs.statSync(name, { throwIfNoEntry: false })?.isFile()) {
    status = 200;
    res.writeHead(200, { 'content-type': 'application/octet-stream' });
    fs.createReadStream(name).pipe(res);
  } else {
    res.writeHead(404).end('not here\n');
  }
  console.log(`nodenet: GET ${req.url} ${status}`);
  if (req.url === '/nodenet-done') {
    res.on('finish', () => {
      server.close();
      server.closeAllConnections(); // a kept-alive connection would hold it open
    });
  }
});
server.listen(Number(port), () => console.log(`nodenet: serving ${root} on ${port}`));
