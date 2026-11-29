package telemetry

// Collector commands that run where the engine lives: inside the gpu-workbench container, through
// `incus exec -T`. They are not Go code; they use what the container has (python3 3.12, sh, coreutils,
// nvidia-smi). Every long-running command exits when its stdin closes, so a collector never outlives the host
// process that owns its pipe, and nothing is left behind in the container: no files, no units, no processes.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// pyParse is the Prometheus text parser shared by the scraper and the probe. It keeps every `vllm:` series except
// histogram buckets and `_created` stamps, plus http_requests_total and process_start_time_seconds. The labels
// `engine` and `model_name` are dropped (values summed); the rest stay in the key, sorted:
// `vllm:request_success_total{finished_reason=stop}`. `*_info` series go to the header instead.
const pyParse = `
import re
LINE = re.compile(r'^([a-zA-Z_:][a-zA-Z0-9_:]*)(?:\{(.*)\})?\s+(\S+)')
LBL = re.compile(r'([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\]|\\.)*)"')
DROP = ("engine", "model_name")
OTHER = ("http_requests_total", "process_start_time_seconds")
def parse(text):
    vals, info, models, engines = {}, {}, set(), set()
    for line in text.splitlines():
        if not line or line[0] == "#":
            continue
        m = LINE.match(line)
        if not m:
            continue
        name, lbl, val = m.group(1), m.group(2) or "", m.group(3)
        if name.endswith("_bucket") or name.endswith("_created"):
            continue
        if not (name.startswith("vllm:") or name in OTHER):
            continue
        labels = dict(LBL.findall(lbl))
        if "model_name" in labels:
            models.add(labels["model_name"])
        if "engine" in labels:
            engines.add(labels["engine"])
        if name.endswith("_info"):
            info[name] = labels
            continue
        try:
            v = float(val)
        except ValueError:
            continue
        keep = sorted((k, x) for k, x in labels.items() if k not in DROP)
        key = name + ("{" + ",".join("%s=%s" % kv for kv in keep) + "}" if keep else "")
        vals[key] = vals.get(key, 0.0) + v
    return vals, info, sorted(models), sorted(engines)
def num(v):
    if v == v and v not in (float("inf"), float("-inf")) and v == int(v) and abs(v) < 2 ** 53:
        return int(v)
    return v
`

// pyScraper is the 1 s engine scraper: one kept-alive HTTP connection to /metrics, one JSON line per scrape:
//
//	{"kind":"header","t","info":{<*_info labels>},"models","engines","every"}   first, and when the info changes
//	{"t","d":ms,"full":true,"v":{...every series...}}                           every FULL-th sample, after errors
//	{"t","d":ms,"v":{...only the series that changed...},"gone":[...]?}
//	{"t","err":"..."}                                                            failed after one reconnect
//
// `t` is the container clock at the start of the scrape.
const pyScraper = pyParse + `
import http.client, json, os, sys, threading, time
HOST, PORT, EVERY, FULL = sys.argv[1], int(sys.argv[2]), float(sys.argv[3]), int(sys.argv[4])
def watch_stdin():
    try:
        while os.read(0, 4096):
            pass
    except OSError:
        pass
    os._exit(0)
threading.Thread(target=watch_stdin, daemon=True).start()
def out(rec):
    try:
        sys.stdout.write(json.dumps(rec, separators=(",", ":")) + "\n")
        sys.stdout.flush()
    except (OSError, ValueError):
        os._exit(0)
conn = None
last, last_info, n = {}, None, 0
def fetch():
    global conn
    reused = conn is not None
    try:
        if conn is None:
            conn = http.client.HTTPConnection(HOST, PORT, timeout=5)
        conn.request("GET", "/metrics")
        r = conn.getresponse()
        body = r.read()
        if r.status != 200:
            raise RuntimeError("HTTP %d" % r.status)
        return body
    except Exception:
        try:
            conn.close()
        except Exception:
            pass
        conn = None
        if reused:
            return fetch()
        raise
nxt = time.monotonic()
while True:
    t, tm = time.time(), time.monotonic()
    try:
        body = fetch()
        vals, info, models, engines = parse(body.decode("utf-8", "replace"))
        d = round((time.monotonic() - tm) * 1000, 1)
        if info != last_info:
            out({"kind": "header", "t": round(t, 3), "info": info, "models": models, "engines": engines, "every": EVERY})
            last_info, last = info, {}
        full = n % FULL == 0 or not last
        rec = {"t": round(t, 3), "d": d}
        if full:
            rec["full"] = True
            rec["v"] = {k: num(v) for k, v in vals.items()}
        else:
            rec["v"] = {k: num(v) for k, v in vals.items() if last.get(k) != v}
            gone = [k for k in last if k not in vals]
            if gone:
                rec["gone"] = gone
        out(rec)
        last = vals
        n += 1
    except Exception as e:
        out({"t": round(t, 3), "err": (type(e).__name__ + ": " + str(e))[:160]})
        last, n = {}, 0
    nxt += EVERY
    now = time.monotonic()
    if nxt <= now:
        nxt = now + EVERY - ((now - nxt) % EVERY)
    time.sleep(max(0.0, nxt - time.monotonic()))
`

// pyProbe answers "ping" with the container clock, "info" with the engine unit's systemd state, "scrape" with one
// metrics sample, and exits on "quit" or stdin EOF.
const pyProbe = pyParse + `
import hashlib, json, os, socket, subprocess, sys, time, http.client
UNIT, HOST, PORT = sys.argv[1], sys.argv[2], int(sys.argv[3])
PROPS = "NRestarts,ExecMainPID,MainPID,InvocationID,ActiveState,SubState,Result,ExecMainStartTimestamp," \
        "ActiveEnterTimestamp,ActiveEnterTimestampMonotonic,ExecMainCode,ExecMainStatus,LoadState"
def info():
    d = {"hostname": socket.gethostname(), "utc_offset_s": time.localtime().tm_gmtoff}
    try:
        p = subprocess.run(["systemctl", "show", UNIT, "--timestamp=unix", "-p", PROPS], capture_output=True,
                           text=True, timeout=10)
        d["systemd"] = dict(l.split("=", 1) for l in p.stdout.splitlines() if "=" in l)
        if p.returncode:
            d["systemd_err"] = p.stderr.strip()[:200]
    except Exception as e:
        d["systemd_err"] = repr(e)[:200]
    return d
def scrape():
    try:
        c = http.client.HTTPConnection(HOST, PORT, timeout=5)
        c.request("GET", "/metrics")
        r = c.getresponse()
        body = r.read()
        c.close()
        if r.status != 200:
            raise RuntimeError("HTTP %d" % r.status)
        vals = parse(body.decode("utf-8", "replace"))[0]
        return {"t": time.time(), "v": {k: num(v) for k, v in vals.items() if abs(v) < float("inf")}}
    except Exception as e:
        return {"t": time.time(), "err": repr(e)[:200]}
def log_counters(path, oom, fatal):
    try:
        with open(path, "rb") as f:
            st = os.fstat(f.fileno())
            if st.st_size > 64 * 1024 * 1024:
                raise ValueError("engine log exceeds snapshot read limit")
            data = f.read(st.st_size)
            current = os.stat(path)
            if (st.st_dev, st.st_ino) != (current.st_dev, current.st_ino) or len(data) != st.st_size or current.st_size < len(data):
                raise ValueError("engine log changed during snapshot")
        lines = data.decode("utf-8", "replace").splitlines()
        return {"file": "%d:%d" % (st.st_dev, st.st_ino), "bytes": len(data),
                "head_sha256": hashlib.sha256(data[:4096]).hexdigest() if len(data) >= 4096 else "",
                "oom_lines": sum(bool(re.search(oom, line)) for line in lines),
                "fatal_lines": sum(bool(re.search(fatal, line)) for line in lines)}
    except (OSError, ValueError) as e:
        return {"error": str(e)[:200]}
def boundary():
    before = info()
    metrics = scrape()
    if "v" in metrics:
        keys = {"vllm:num_preemptions_total", "vllm:num_requests_running", "vllm:num_requests_waiting",
                "vllm:request_success_total", "http_requests_total", "process_start_time_seconds"}
        metrics["v"] = {k: v for k, v in metrics["v"].items() if k.split("{", 1)[0] in keys}
    log = log_counters(*sys.argv[4:7])
    after = info()
    return {"unit": before["systemd"], "unit_error": before.get("systemd_err") or after.get("systemd_err", ""),
            "metrics": metrics, "log": log, "unit_after": after["systemd"]}
for line in sys.stdin:
    cmd = line.strip()
    if cmd == "ping":
        out = repr(time.time())
    elif cmd == "info":
        out = json.dumps(info())
    elif cmd == "scrape":
        out = json.dumps(scrape())
    elif cmd == "boundary":
        out = json.dumps(boundary())
    else:
        break
    sys.stdout.write(out + "\n")
    sys.stdout.flush()
`

// shEngineLog: the last 64 KiB of the engine log before start (backlog), a marker, then the live log from the
// size at start on (tail -F follows a truncated or replaced log, and its notice is in the stream).
const shEngineLog = `F="$1"
S=$(stat -c %s "$F" 2>/dev/null || echo 0)
B=$((S > 65536 ? S - 65536 : 0))
echo "##lmark backlog size=$S from=$B"
if [ "$S" -gt 0 ]; then tail -c +$((B + 1)) "$F" | head -c $((S - B)); echo; fi
echo "##lmark live from=$S"
tail -c +$((S + 1)) -F "$F" 2>&1 &
p=$!
cat >/dev/null
kill $p 2>/dev/null
wait $p 2>/dev/null
`

// GPUQuery is the nvidia-smi query of RFC-0006 section 1.
const GPUQuery = "timestamp,index,power.draw,memory.used,utilization.gpu"

// shGuard runs "$@" in the background and stops it when stdin closes.
const shGuard = `"$@" &
p=$!
cat >/dev/null
kill $p 2>/dev/null
wait $p 2>/dev/null
`

func (c Config) remote(argv ...string) []string {
	if c.Remote == "local" {
		return argv
	}
	return append([]string{"incus", "exec", "-T", c.IncusTarget, "--project", c.IncusProject, "--"}, argv...)
}

func (c Config) scraperArgv() []string {
	return c.remote(c.RemotePython, "-u", "-c", pyScraper, c.EngineHost, strconv.Itoa(c.EnginePort),
		fmtF(c.ScrapeEvery.Seconds()), strconv.Itoa(c.ScrapeFullEvery))
}

func (c Config) gpuArgv() []string {
	return c.remote("sh", "-c", shGuard, "sh", c.NvidiaSMI, "--query-gpu="+GPUQuery, "--format=csv", "-lms",
		strconv.Itoa(c.GPUEveryMS))
}

func (c Config) engineLogArgv() []string {
	return c.remote("sh", "-c", shEngineLog, "sh", c.EngineLog)
}

func (c Config) probeArgv() []string {
	return c.remote(c.RemotePython, "-u", "-c", pyProbe, c.EngineUnit, c.EngineHost, strconv.Itoa(c.EnginePort),
		c.EngineLog, reOOM.String(), reFatal.String())
}

// ---- probe

type clockInfo struct {
	OffsetS float64 `json:"offset_s"`
	RTTS    float64 `json:"rtt_s"`
	HostT   float64 `json:"host_t"`
	Note    string  `json:"note"`
}

type probeInfo struct {
	Hostname   string            `json:"hostname"`
	UTCOffsetS float64           `json:"utc_offset_s"`
	Systemd    map[string]string `json:"systemd"`
	SystemdErr string            `json:"systemd_err,omitempty"`
}

type probeScrape struct {
	T   float64             `json:"t"`
	V   map[string]*float64 `json:"v,omitempty"`
	Err string              `json:"err,omitempty"`
}

// snapshot is one probe session: clock offset, engine unit state and optionally one metrics sample.
type snapshot struct {
	T      float64      `json:"t"`
	Clock  *clockInfo   `json:"clock,omitempty"`
	Info   *probeInfo   `json:"info,omitempty"`
	Scrape *probeScrape `json:"scrape,omitempty"`
	Error  string       `json:"error,omitempty"`
}

type probe struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	cancel context.CancelFunc
}

func startProbe(cfg Config, timeout time.Duration) (*probe, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	argv := cfg.probeArgv()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	var stderr strings.Builder
	cmd.Stderr = &limitedWriter{w: &stderr, n: 400}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &probe{cmd: cmd, in: in, out: bufio.NewReader(out), cancel: cancel}, nil
}

func (p *probe) ask(q string) (string, error) {
	if _, err := io.WriteString(p.in, q+"\n"); err != nil {
		return "", err
	}
	line, err := p.out.ReadString('\n')
	if err != nil {
		return "", errors.New("probe ended: " + errText(err))
	}
	return strings.TrimSpace(line), nil
}

func (p *probe) clock(pings int) (*clockInfo, error) {
	var best *clockInfo
	for i := 0; i < pings; i++ {
		a := epoch(time.Now())
		ans, err := p.ask("ping")
		if err != nil {
			return nil, err
		}
		b := epoch(time.Now())
		remote, err := strconv.ParseFloat(ans, 64)
		if err != nil {
			return nil, errors.New("probe ping: " + trunc(ans, 80))
		}
		if rtt := b - a; best == nil || rtt < best.RTTS {
			best = &clockInfo{OffsetS: round(remote-(a+b)/2, 6), RTTS: round(rtt, 6), HostT: r3(b)}
		}
	}
	best.Note = sprintf("offset = container clock - host clock, from the fastest of %d pings", pings)
	return best, nil
}

func (p *probe) close() {
	_, _ = io.WriteString(p.in, "quit\n")
	_ = p.in.Close()
	done := make(chan struct{})
	go func() { _ = p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = p.cmd.Process.Kill()
		<-done
	}
	p.cancel()
}

// takeSnapshot never fails: errors are recorded in the snapshot.
func takeSnapshot(cfg Config, scrape bool) snapshot {
	s := snapshot{T: r3(epoch(time.Now()))}
	p, err := startProbe(cfg, 20*time.Second)
	if err != nil {
		s.Error = errText(err)
		return s
	}
	defer p.close()
	if s.Clock, err = p.clock(6); err != nil {
		s.Error = errText(err)
		return s
	}
	ans, err := p.ask("info")
	if err == nil {
		var in probeInfo
		if err = json.Unmarshal([]byte(ans), &in); err == nil {
			s.Info = &in
		}
	}
	if err != nil {
		s.Error = errText(err)
		return s
	}
	if scrape {
		ans, err := p.ask("scrape")
		if err == nil {
			var sc probeScrape
			if err = json.Unmarshal([]byte(ans), &sc); err == nil {
				s.Scrape = &sc
			}
		}
		if err != nil {
			s.Error = errText(err)
		}
	}
	return s
}

type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(b []byte) (int, error) {
	if l.n > 0 {
		k := min(len(b), l.n)
		_, _ = l.w.Write(b[:k])
		l.n -= k
	}
	return len(b), nil
}
