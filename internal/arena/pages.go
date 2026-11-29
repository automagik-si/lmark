package arena

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type asset struct {
	mime, body string
	pin        [32]byte
}

func newAsset(mime, body string) asset {
	return asset{mime, body, sha256.Sum256([]byte(body))}
}

func (a asset) serve(w http.ResponseWriter, r *http.Request) {
	if sha256.Sum256([]byte(a.body)) != a.pin {
		http.Error(w, "asset unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", a.mime)
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(a.body))
}

func hashSource(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

const deny = "default-src 'none'; base-uri 'none'; form-action 'none'; object-src 'none'; worker-src 'none'; "

type document struct {
	asset
	script string
}

func (d document) policy(origin, parent string) string {
	return deny + "connect-src 'none'; frame-src 'none'; sandbox allow-scripts; frame-ancestors " + parent +
		"; script-src " + hashSource(d.script) + "; media-src " + origin
}

func player(parent string) document {
	script := "const parentOrigin = " + strconv.Quote(parent) + ";\n" + playerScript
	body := `<!doctype html><html lang="en"><meta charset="utf-8"><title>Recording player</title>
<video aria-label="Synthetic recording" width="320" height="180" controls loop playsinline disablepictureinpicture controlslist="nodownload noremoteplayback" src="recording.webm"></video>
<script>` + script + `</script></html>`
	return document{newAsset("text/html; charset=utf-8", body), script}
}

const playerScript = `
const player = document.querySelector('video');
window.addEventListener('message', function bind(event) {
  if (event.source !== window.parent || event.origin !== parentOrigin ||
      event.data !== 'arena-player' || event.ports.length !== 1) return;
  window.removeEventListener('message', bind);
  const channel = event.ports[0];
  const report = () => channel.postMessage(!player.paused && !player.ended && !player.seeking &&
    player.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA);
  for (const name of ['playing', 'pause', 'ended', 'waiting', 'seeking', 'seeked', 'emptied']) {
    player.addEventListener(name, report);
  }
  channel.onmessage = event => {
    if (event.data === 'pause') player.pause();
    report();
  };
  window.addEventListener('pagehide', () => channel.close(), {once:true});
  report();
});
`

const shellStyle = `
body { font: 1rem/1.5 system-ui, sans-serif; max-width: 52rem; margin: 3rem auto; padding: 0 1rem; color: #1b2534; }
main { max-width: 45rem; }
nav, .actions { display: flex; flex-wrap: wrap; gap: .6rem 1rem; margin-block: 1rem; }
button, input { font: inherit; }
button { padding: .35rem .8rem; }
iframe { width: min(100%, 360px); height: 210px; border: 1px solid #526579; }
output { display: block; min-height: 1.5em; }
[hidden] { display: none !important; }
`

func shellPolicy(outputs [2]string) string {
	return deny + "frame-ancestors 'none'; connect-src 'self'; frame-src " + strings.Join(outputs[:], " ") +
		"; script-src " + hashSource(shellScript) + "; style-src " + hashSource(shellStyle)
}

func (h shell) page(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !h.e.now().Before(h.e.batch.Closes) {
		forgetCookies(w)
	}
	fmt.Fprintf(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>lmark arena rehearsal</title><style>%s</style><nav><a href="/">Arena</a><a href="/methodology">Methodology</a><a href="/privacy">Privacy</a></nav><main>`, shellStyle)
	switch path {
	case "/methodology":
		fmt.Fprint(w, `<h1>Methodology</h1><p>Cast a ballot after viewing each side for 30 credited seconds. Quality checks determine which sessions enter the private dated cuts. The rehearsal uses Bradley–Terry ratings and reports decision 5 separately.</p>`)
	case "/privacy":
		fmt.Fprint(w, `<h1>Rehearsal privacy</h1><p>This local test records consent, opaque session keys, assignments and ballots. Withdraw consent from the arena to remove linked records and recalculate affected cuts. Linkable records expire 30 days after the batch closes. Only the owner can inspect the private cuts.</p>`)
	default:
		fmt.Fprint(w, shellMarkup)
		fmt.Fprintf(w, "<script>%s</script>", shellScript)
	}
	fmt.Fprint(w, "</main></html>")
}

const shellMarkup = `
<h1>Arena rehearsal</h1>
<form id="enroll">
  <label>Local code <input name="code" type="password" required autocomplete="off"></label>
  <p><label><input name="consent" type="checkbox" required> I consent to the rehearsal privacy notice.</label></p>
  <button>Sign in</button>
</form>
<section id="arena" hidden>
  <div class="actions">
    <button id="draw">Draw a pair</button><button id="close">Finish session</button>
    <button id="withdraw">Withdraw consent</button><button id="boards" hidden>Private dated boards</button>
  </div>
  <p id="brief"></p>
  <section id="comparison" hidden aria-label="Comparison">
    <div class="actions"><button id="show-A">View A</button><button id="show-B">View B</button><button id="skip">Skip pair</button></div>
    <div id="players"></div>
    <p id="credit" aria-live="polite"></p>
    <div id="choices" class="actions" aria-label="Vote">
      <button value="A">A</button><button value="B">B</button>
      <button value="tie">Tie</button><button value="both_bad">Both bad</button>
    </div>
  </section>
  <ul id="cut-links" hidden></ul>
  <pre id="cut" hidden></pre>
</section>
<output id="status" aria-live="polite"></output>
`

const shellScript = `
const byID = id => document.getElementById(id);
const votes = [...byID('choices').querySelectorAll('button')];
let csrf, pair, side = 'A', continuation = '', generation = 0;
let frames = {}, pending = false, busy = false;
const message = s => byID('status').textContent = s;
async function api(path, data) {
  const headers = {'X-Arena-Client':'shell'};
  if (data !== undefined) {
    headers['Content-Type'] = 'application/json';
    if (csrf) headers['X-Arena-CSRF'] = csrf;
  }
  const response = await fetch(path, {
    method:data === undefined ? 'GET' : 'POST', headers,
    body:data === undefined ? undefined : JSON.stringify(data), cache:'no-store'
  });
  const body = await response.json();
  if (!response.ok) throw new Error(body.error);
  return body;
}
function signed(session) {
  csrf = session.csrf;
  byID('enroll').hidden = true;
  byID('arena').hidden = false;
  byID('boards').hidden = session.tier !== 'owner';
  if (session.tier === 'owner' && location.pathname.startsWith('/board/arena/')) {
    openBoard(location.pathname.slice('/board/'.length)).catch(error => message(error.message));
  }
}
function clearPair() {
  generation++;
  for (const item of Object.values(frames)) item.port?.close();
  frames = {};
  pair = null;
  continuation = '';
  byID('players').replaceChildren();
  byID('comparison').hidden = true;
}
function select(name) {
  const old = side;
  side = name;
  for (const [key, item] of Object.entries(frames)) {
    item.frame.hidden = key !== side;
    byID('show-' + key).setAttribute('aria-pressed', String(key === side));
  }
  if (old !== name && frames[old]) {
    frames[old].playing = false;
    frames[old].port?.postMessage('pause');
  }
  observe();
}
function showPair(result) {
  clearPair();
  byID('brief').textContent = result.brief;
  if (!result.handle) { message(result.reason); return; }
  pair = result;
  side = 'A';
  for (const [name, url] of [['A', result.a], ['B', result.b]]) {
    const frame = document.createElement('iframe');
    frame.title = 'Recording ' + name;
    frame.setAttribute('sandbox', 'allow-scripts');
    frame.referrerPolicy = 'no-referrer';
    frame.allow = "publickey-credentials-get 'none'; publickey-credentials-create 'none'; camera 'none'; microphone 'none'; geolocation 'none'";
    const item = {frame, playing:false, initialized:false};
    frames[name] = item;
    frame.addEventListener('load', () => {
      item.port?.close();
      item.playing = false;
      if (item.initialized) { observe(); return; }
      item.initialized = true;
      const port = new MessageChannel();
      item.port = port.port1;
      item.port.onmessage = event => {
        if (item !== frames[name] || typeof event.data !== 'boolean') return;
        if (item.playing !== event.data) { item.playing = event.data; observe(); }
      };
      frame.contentWindow.postMessage('arena-player', '*', [port.port2]);
    });
    frame.src = url;
    byID('players').append(frame);
  }
  byID('comparison').hidden = false;
  for (const button of votes) button.disabled = true;
  byID('credit').textContent = 'A 0 / 30 seconds · B 0 / 30 seconds';
  select('A');
  message('Play each side to begin viewing.');
}
async function observe() {
  if (!pair) return;
  if (busy) { pending = true; return; }
  busy = true;
  const id = generation;
  const visible = !document.hidden, focused = document.hasFocus(), playing = frames[side].playing;
  const action = continuation ? (visible && focused && playing ? 'update' : 'pause') : 'start';
  try {
    const result = await api('/view', {handle:pair.handle, side, action, continuation, playing, visible, focused});
    if (id !== generation) return;
    continuation = result.continuation;
    const [a,b] = result.seconds;
    byID('credit').textContent = 'A ' + a + ' / 30 seconds · B ' + b + ' / 30 seconds';
    for (const button of votes) button.disabled = a < pair.minimum || b < pair.minimum;
  } catch (error) {
    if (id !== generation) return;
    continuation = '';
    message(error.message);
  } finally {
    busy = false;
    if (pending) { pending = false; observe(); }
  }
}
function action(id, work) {
  byID(id).onclick = async () => {
    try { await work(); } catch (error) { message(error.message); }
  };
}
byID('enroll').onsubmit = async event => {
  event.preventDefault();
  const code = event.currentTarget.elements.code;
  try {
    signed(await api('/sessions', {code:code.value, consent:'synthetic-notice/1'}));
    code.value = '';
    message('Signed in.');
  } catch (error) { message(error.message); }
};
action('draw', async () => {
  const result = await api('/pairs', {});
  if (pair?.handle === result.handle) return;
  showPair(result);
});
action('skip', async () => {
  await api('/pairs/skip', {handle:pair.handle});
  clearPair();
  message('Pair skipped.');
});
action('close', async () => {
  const result = await api('/sessions/close', {});
  clearPair();
  message('Session complete. Receipt ' + result.receipt + '.');
});
action('withdraw', async () => {
  await api('/consent/withdraw', {});
  window.location.assign('/');
});
async function openBoard(id) {
  byID('cut').textContent = JSON.stringify(await api('/boards/' + id), null, 2);
  byID('cut').hidden = false;
}
action('boards', async () => {
  const links = byID('cut-links');
  links.replaceChildren();
  for (const cut of await api('/boards')) {
    const entry = document.createElement('li');
    const link = document.createElement('a');
    link.href = '/board/' + cut.ID;
    link.textContent = cut.ID + ' · ' + cut.Tier + ' · ' + cut.Reason;
    entry.append(link);
    links.append(entry);
  }
  links.hidden = false;
});
for (const name of ['A','B']) action('show-' + name, () => select(name));
for (const button of votes) button.onclick = async () => {
  try {
    const result = await api('/votes', {handle:pair.handle, outcome:button.value});
    clearPair();
    message('A was ' + result.reveal[0] + '. B was ' + result.reveal[1] + '. Receipt ' + result.receipt + '.');
  } catch (error) { message(error.message); }
};
document.addEventListener('visibilitychange', observe);
window.addEventListener('focus', observe);
window.addEventListener('blur', observe);
window.setInterval(observe, 5000);
api('/session').then(signed).catch(() => {});
`
