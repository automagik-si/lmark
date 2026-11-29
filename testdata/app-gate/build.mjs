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

const scenario = readFileSync('case.txt', 'utf8').trim();
const fixtureDir = scenario === 'public-only' ? 'retained-public' : 'fixtures';
const names = [...new Set(labels(join(fixtureDir, 'results')))].sort();
const escape = text => text.replaceAll('&', '&amp;').replaceAll('<', '&lt;');
const mobile = scenario === 'blank-mobile' ? '@media(max-width:500px){main{display:none}}' : '';
const exception = scenario === 'delayed-exception'
  ? '<script>setTimeout(() => { throw Error("fixture exception"); }, 5000)</script>' : '';
const egress = scenario === 'denied-egress'
  ? '<script>new Worker("/worker.js")</script>' : '';
const localTargets = scenario === 'good'
  ? '<iframe title="local frame" src="/frame"></iframe><script>new Worker("/worker.js"); navigator.serviceWorker.register("/service.js")</script>'
  : '';
writeFileSync('index.html', `<!doctype html><html lang="en">
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="icon" href="data:,"><title>Calibration standings</title>
<style>
body{margin:0;background:white;color:#152332;font:18px system-ui}
main{max-width:850px;margin:auto;padding:24px} h1{margin:0 0 18px}
ul{padding:0;list-style:none} li{margin:8px 0;padding:12px;background:#d8e6ef;border-left:8px solid #35576f}
${mobile}
</style>
<main><h1>Calibration standings</h1><ul>${names.map(n => '<li>' + escape(n) + '</li>').join('')}</ul></main>
${localTargets}${exception}${egress}</html>`);
