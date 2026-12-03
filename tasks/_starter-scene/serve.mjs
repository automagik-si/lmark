// Zero-dependency static server for built Realism-Bench scenes (serves dist/ only).
import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { extname, join, normalize, resolve } from 'node:path';
import { existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const ROOT = resolve(fileURLToPath(new URL('./dist', import.meta.url)));
const PORT = parseInt(process.env.PORT || '8080', 10);

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
};

createServer(async (req, res) => {
  try {
    const u = new URL(req.url || '/', 'http://127.0.0.1');
    let pathname = decodeURIComponent(u.pathname);
    if (pathname === '/') pathname = '/index.html';
    const candidate = resolve(ROOT, '.' + normalize('/' + pathname));
    if (!candidate.startsWith(ROOT) || !existsSync(candidate)) {
      res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' }).end('Not found');
      return;
    }
    const ext = extname(candidate).toLowerCase();
    const mime = MIME[ext];
    if (!mime) {
      res.writeHead(403, { 'Content-Type': 'text/plain; charset=utf-8' }).end('Forbidden asset type');
      return;
    }
    const data = await readFile(candidate);
    res.writeHead(200, {
      'Content-Type': mime,
      'Cache-Control': 'no-store',
    });
    res.end(data);
  } catch (err) {
    res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' }).end(String(err));
  }
}).listen(PORT, '127.0.0.1', () => {
  console.log(`Realism-Bench scene listening on http://127.0.0.1:${PORT}/`);
});
