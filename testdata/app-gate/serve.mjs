import http from 'node:http';
import {readFileSync} from 'node:fs';

const scenario = readFileSync('case.txt', 'utf8').trim();
if (scenario === 'denied-egress') {
  // Documentation-range address, reached only inside the offline namespace.
  fetch('http://192.0.2.1:9/', {signal: AbortSignal.timeout(1000)}).catch(() => {});
}

const html = readFileSync('index.html');
http.createServer((req, res) => {
  if (req.url !== '/') {
    res.writeHead(404).end();
    return;
  }
  res.writeHead(200, {'Content-Type': 'text/html; charset=utf-8'}).end(html);
}).listen(Number(process.env.PORT), '127.0.0.1');
