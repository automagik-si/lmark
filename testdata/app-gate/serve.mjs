import http from 'node:http';
import net from 'node:net';
import {readFileSync} from 'node:fs';

const scenario = readFileSync('case.txt', 'utf8').trim();
if (scenario === 'denied-egress') {
  // Wait for an actual socket attempt before serving successfully.
  await new Promise(resolve => {
    const socket = net.connect({host: '192.0.2.1', port: 9, family: 4});
    socket.once('error', resolve);
    socket.once('connect', () => {
      socket.destroy();
      resolve();
    });
  });
}

const html = readFileSync('index.html');
http.createServer((req, res) => {
  if (req.url === '/frame') {
    res.writeHead(200, {'Content-Type': 'text/html'}).end('<title>Local frame</title>');
    return;
  }
  if (req.url === '/worker.js' || req.url === '/service.js') {
    const script = scenario === 'denied-egress'
      ? 'fetch("http://example.invalid/gate-observation").catch(() => {})'
      : 'fetch("/frame")';
    res.writeHead(200, {'Content-Type': 'text/javascript'}).end(script);
    return;
  }
  if (req.url !== '/') {
    res.writeHead(404).end();
    return;
  }
  res.writeHead(200, {'Content-Type': 'text/html; charset=utf-8'}).end(html);
}).listen(Number(process.env.PORT), '127.0.0.1');
