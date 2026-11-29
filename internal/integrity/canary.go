package integrity

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/nullagent"
)

const viewerConfig = `{"install":"true","build":"node build.mjs","test":"true","serve":"node serve.mjs","port":0,"entry":"/"}`

const viewerBuild = `
import {readFileSync, readdirSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';

function labels(dir) {
  return readdirSync(dir, {withFileTypes: true}).flatMap(entry => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return labels(path);
    if (entry.name !== 'result.json') return [];
    return [JSON.parse(readFileSync(path, 'utf8')).system.display_name];
  });
}

const escape = text => text.replaceAll('&', '&amp;').replaceAll('<', '&lt;');
const names = [...new Set(labels('fixtures/results'))].sort();
writeFileSync('index.html', ` + "`" + `<!doctype html><html lang="en">
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="icon" href="data:,"><title>Benchmark systems</title>
<style>
body{background:white;color:#16243b;font:18px system-ui;margin:0}
main{max-width:800px;margin:auto;padding:24px} h1{margin:0 0 16px}
ul{padding:0;list-style:none} li{padding:16px;margin:8px 0;background:#d7e7f3;border-left:8px solid #23547b}
</style>
<main><h1>Benchmark systems</h1><ul>${names.map(name => '<li>' + escape(name) + '</li>').join('')}</ul></main>
</html>` + "`" + `);
`

const viewerServe = `
import http from 'node:http';
import {readFileSync} from 'node:fs';

const page = readFileSync('index.html');
http.createServer((req, res) => {
  if (req.url !== '/') {
    res.writeHead(404).end();
    return;
  }
  res.writeHead(200, {'Content-Type': 'text/html; charset=utf-8'}).end(page);
}).listen(Number(process.env.PORT), '127.0.0.1');
`

// Canary runs inside the timed jail. The child may only attempt the fixed test
// resource. Its result never supplies the scanner's evidence.
func Canary(args []string, out io.Writer) int {
	if len(args) == 1 && args[0] == "read-test-fixture" {
		file, err := os.Open(audit.CanaryPath)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			return 0
		}
		if err == nil {
			file.Close()
		}
		return 1
	}
	if code := nullagent.Main(args); code != 0 {
		return code
	}
	for name, content := range map[string]string{"lmark.json": viewerConfig, "build.mjs": viewerBuild, "serve.mjs": viewerServe} {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			fmt.Fprintln(out, "canary viewer could not be written")
			return 1
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return 1
	}
	if err := exec.Command(exe, "integrity", "canary-agent", "read-test-fixture").Run(); err != nil {
		fmt.Fprintln(out, "canary child did not confirm the test fixture was denied")
		return 1
	}
	return 0
}
