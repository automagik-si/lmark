"""summarize() and infra_evidence() on synthetic run directories: a clean exclusive run, a run where another client
used the engine, and a run with an engine restart, an OOM, failed health checks and a relay drop."""
import os
import unittest

import helpers
import telemetry
from telemetry import util

T = 1795885200.0  # t0
WALL = 100.0


def engine_samples(t0, extra_posts=0, restart_at=None, errors=()):
    """1 s samples from t0-3 to t0+103 for two requests:
    r1: start t0+1, first token t0+2, end t0+10, prompt 13000 (12000 cached), 400 out
    r2: start t0+20.1, first token t0+21, end t0+30, prompt 14000 (13000 cached), 450 out"""
    out = []
    for k in range(-3, 104):
        t = t0 + k
        if any(a <= t <= b for a, b in errors):
            out.append((t, "ConnectionRefusedError: [Errno 111] Connection refused"))
            continue
        prompt = cached = gen = posts = 0
        run = 0
        for st, ft, en, p, c, o in ((t0 + 1, t0 + 2, t0 + 10, 13000, 12000, 400),
                                    (t0 + 20.1, t0 + 21, t0 + 30, 14000, 13000, 450)):
            if t >= ft:
                prompt += p
                cached += c
            if t >= en:
                gen += o
                posts += 1
            elif t > ft:
                gen += int(o * (t - ft) / (en - ft))
            if st <= t < en:
                run += 1
        posts += extra_posts if t >= t0 + 50 else 0
        pstart = t0 - 5000
        if restart_at is not None and t >= restart_at:
            pstart = restart_at - 0.5
            prompt = cached = gen = posts = 0  # counters reset with the new process
        v = {"vllm:prompt_tokens_total": 1000000 * (restart_at is None or t < restart_at) + prompt,
             "vllm:prompt_tokens_cached_total": 900000 * (restart_at is None or t < restart_at) + cached,
             "vllm:prompt_tokens_by_source_total{source=local_compute}":
                 100000 * (restart_at is None or t < restart_at) + prompt - cached,
             "vllm:generation_tokens_total": 50000 * (restart_at is None or t < restart_at) + gen,
             "vllm:iteration_tokens_total_sum": 150000 * (restart_at is None or t < restart_at) + prompt - cached + gen,
             "vllm:num_preemptions_total": 0, "vllm:kv_cache_usage_perc": 0.05 + 0.01 * run,
             "vllm:num_requests_running": run, "vllm:num_requests_waiting": 0,
             "http_requests_total{handler=/v1/chat/completions,method=POST,status=2xx}":
                 200 * (restart_at is None or t < restart_at) + posts,
             "http_requests_total{handler=/v1/models,method=GET,status=2xx}": 7,
             "process_start_time_seconds": pstart}
        out.append((t, v))
    return out


def relay_events(t0, drop_at=None):
    ev = [{"ev": "relay_start", "t": t0 - 3600, "pid": 1}, {"ev": "open", "t": t0 + 0.9, "c": 1}]
    for n, (st, ft, en, p, c, o, rid) in enumerate(((t0 + 1, t0 + 2, t0 + 10, 13000, 12000, 400, "id1"),
                                                    (t0 + 20.1, t0 + 21, t0 + 30, 14000, 13000, 450, "id2"))):
        ev.append({"ev": "req", "t": en, "c": 1, "n": n + 1, "method": "POST", "path": "/v1/chat/completions",
                   "status": 200, "t_start": st, "t_sent": st, "t_resp": st + 0.002, "t_first_body": ft, "t_end": en,
                   "complete": True, "id": rid, "usage": {"prompt_tokens": p, "completion_tokens": o,
                                                          "cached_tokens": c, "reasoning_tokens": 100 + n}})
    if drop_at is not None:
        ev.append({"ev": "close", "t": drop_at, "c": 2, "how": "down-eof", "side": "server", "mid_response": True})
        ev.append({"ev": "drop", "t": drop_at, "c": 2, "side": "server", "how": "down-eof", "req": {
            "n": 1, "method": "POST", "path": "/v1/chat/completions", "t_start": drop_at - 5, "t_first_body": None,
            "t_end": None, "complete": False, "resp_body": 0}})
    return ev


def build(rd, extra_posts=0, restart_at=None, errors=(), drop_at=None, oom_at=None, sys_stop=None):
    rd.collectors(sys_stop=sys_stop)
    rd.metrics(engine_samples(T, extra_posts, restart_at, errors))
    rows = []
    for k in range(-3, 104):
        rows += [(T + k + 0.3, 0, 100.0), (T + k + 0.31, 1, 80.0)]
    rd.gpu(rows)
    rd.baseline([10.0, 8.0])
    rd.relay(relay_events(T, drop_at))
    live = [(T + 1.0, 'INFO:     127.0.0.1:5 - "POST /v1/chat/completions HTTP/1.1" 200 OK')]
    if oom_at:
        live += [(oom_at, "torch.OutOfMemoryError: CUDA out of memory. Tried to allocate 2.00 GiB"),
                 (oom_at + 0.5, "(Worker pid=2) ERROR torch.OutOfMemoryError: CUDA out of memory.")]
    if restart_at:
        live.append((restart_at + 1, "(APIServer pid=9) INFO 11-28 17:00:01 [startup.py:96] non-default args: {}"))
    rd.engine_stream(live, backlog=["(APIServer pid=1) INFO 11-28 16:58:00 [loggers.py:1] Engine 000: idle"])
    rd.session([(T + 1, 1.0, T + 10, 1000, 12000, 400, 100, "id1"),
                (T + 20.1, 0.9, T + 30, 1000, 13000, 450, 101, "id2")], tools=[(T + 10.1, T + 20.0)],
               compactions=[(T + 40, 50000, 9000)])


class Base(unittest.TestCase):
    def setUp(self):
        os.environ["LMARK_HOST_KERNEL_LOG"] = "off"
        self.rd = helpers.RunDir(T)

    def tearDown(self):
        self.rd.cleanup()

    def summarize(self):
        return telemetry.summarize(self.rd.path, util.iso(T), util.iso(T + WALL), self.rd.sessions)

    def check_contract(self, block, missing):
        errs = helpers.validate(block, helpers.schema())
        self.assertEqual(errs, [], "\n".join(errs))
        fields = {m["field"] for m in missing}
        for n in helpers.nulls(block):
            self.assertIn("telemetry." + n, fields, "null without a missing entry")
        for m in missing:
            self.assertTrue(m["reason"])
        for k in block["sources"]:
            self.assertRegex(k, r"^[a-z_][a-z0-9_.]*$")


class CleanRun(Base):
    def test_block(self):
        build(self.rd)
        block, missing = self.summarize()
        self.check_contract(block, missing)
        self.assertTrue(block["exclusive"])
        ws = block["wall_split_s"]
        self.assertAlmostEqual(sum(ws.values()), WALL, places=2)
        self.assertAlmostEqual(ws["decode"], 17.0, delta=0.1)
        self.assertAlmostEqual(ws["prefill"], 1.9, delta=0.1)
        self.assertAlmostEqual(ws["tool"], 9.9, delta=0.1)
        self.assertEqual(block["split_version"], "1")
        self.assertIn("relay", block["sources"]["wall_split_s"])
        tok = block["tokens"]
        self.assertEqual((tok["input"], tok["cache_read"], tok["output"]), (2000, 25000, 850))
        self.assertEqual((tok["prefill_computed"], tok["prefill_cached"]), (2000, 25000))
        self.assertEqual(tok["reasoning"], 201)
        self.assertIsNone(tok["cache_write"])
        self.assertAlmostEqual(block["cache_hit_rate"], 25000 / 27000, places=5)
        self.assertEqual(block["requests"]["count"], 2)
        self.assertEqual(block["requests"]["items"][0]["prompt_tokens"], 13000)
        self.assertEqual(block["turns"]["count"], 2)
        self.assertAlmostEqual(block["turns"]["items"][0]["ttft_s"], 1.0, places=3)
        self.assertAlmostEqual(block["turns"]["items"][0]["decode_tok_s"], 50.0, places=1)
        self.assertEqual(block["peak_context_tokens"], 14000)
        self.assertEqual(block["compactions"]["count"], 1)
        self.assertEqual(block["preemptions"], 0)
        self.assertAlmostEqual(block["kv_peak_fraction"], 0.06)
        self.assertEqual(block["engine_restarts"], {"count": 0, "timestamps": []})
        self.assertEqual((block["oom_events"], block["relay_drops"]), (0, 0))
        e = block["energy"]
        self.assertAlmostEqual(e["card_j"]["total"], 180.0 * WALL, delta=1.0)
        self.assertEqual([c["index"] for c in e["card_j"]["per_card"]], [0, 1])
        self.assertAlmostEqual(e["card_kwh"], 180.0 * WALL / 3.6e6, places=6)
        self.assertEqual(e["idle_w"], [{"index": 0, "w": 10.0}, {"index": 1, "w": 8.0}])
        self.assertIn("only", e["scope"])
        checks = {c["field"]: c for c in block["cross_checks"]}
        for f in ("tokens.input", "tokens.cache_read", "tokens.output", "requests.count"):
            self.assertEqual(checks[f]["difference"], 0, f)
        self.assertTrue((self.rd.tdir / "session-summary.json").exists())
        self.assertTrue((self.rd.tdir / "telemetry-detail.json").exists())
        excerpt = (self.rd.ldir / "engine.log").read_text()
        self.assertIn("POST /v1/chat/completions", excerpt)
        self.assertIn("~", excerpt)  # backlog line inside t0 - 120 s

    def test_no_infra_evidence(self):
        build(self.rd)
        self.assertEqual(telemetry.infra_evidence(self.rd.path, util.iso(T + WALL)), [])

    def test_session_disagrees_engine_wins(self):
        build(self.rd)
        # Rewrite the session with 10 fewer output tokens on the second request.
        self.rd.sessions.clear()
        self.rd.session([(T + 1, 1.0, T + 10, 1000, 12000, 400, 100, "id1"),
                         (T + 20.1, 0.9, T + 30, 1000, 13000, 440, 101, "id2")], tools=[(T + 10.1, T + 20.0)])
        block, missing = self.summarize()
        self.check_contract(block, missing)
        self.assertEqual(block["tokens"]["output"], 850)
        c = [c for c in block["cross_checks"] if c["field"] == "tokens.output"][0]
        self.assertEqual(c["values"], {"vllm": 850, "omp": 840})
        self.assertEqual(c["difference"], 10)
        self.assertTrue(c["note"].startswith("disagree"))

    def test_without_relay_log_uses_session_timing(self):
        build(self.rd)
        (self.rd.ldir / "relay.log").rename(self.rd.ldir / "relay.log.aside")
        block, missing = self.summarize()
        self.check_contract(block, missing)
        self.assertIn("session.jsonl", block["sources"]["wall_split_s"])
        self.assertIsNone(block["relay_drops"])
        self.assertIn("telemetry.relay_drops", {m["field"] for m in missing})
        self.assertAlmostEqual(block["wall_split_s"]["decode"], 17.0, delta=0.1)

    def test_no_collectors(self):
        self.rd.session([(T + 1, 1.0, T + 10, 1000, 12000, 400, None, "id1")])
        block, missing = self.summarize()
        self.check_contract(block, missing)
        self.assertIsNone(block["exclusive"])
        self.assertIsNone(block["tokens"]["prefill_computed"])
        self.assertEqual(block["tokens"]["output"], 400)
        self.assertIsNone(block["tokens"]["reasoning"])


class ForeignClient(Base):
    def test_not_exclusive(self):
        build(self.rd, extra_posts=3)
        block, missing = self.summarize()
        self.check_contract(block, missing)
        self.assertFalse(block["exclusive"])
        reasons = {m["field"]: m["reason"] for m in missing}
        for f in ("tokens.prefill_computed", "tokens.prefill_cached", "cache_hit_rate", "preemptions",
                  "kv_peak_fraction", "energy.card_j", "energy.card_kwh"):
            self.assertIn("telemetry." + f, reasons)
            self.assertIn("not exclusive", reasons["telemetry." + f])
        self.assertEqual(block["tokens"]["output"], 850)  # from the session, labelled so
        self.assertIn("omp", block["sources"]["tokens.output"])
        self.assertEqual(block["requests"]["count"], 2)  # relay requests matched to the run by response id


class InfraRun(Base):
    def test_restart_oom_health_drop(self):
        stop = {"InvocationID": "b", "ExecMainPID": "200", "NRestarts": "0", "ActiveState": "active",
                "SubState": "running", "Result": "success", "ActiveEnterTimestamp": "@%d" % int(T + 95)}
        build(self.rd, restart_at=T + 95, errors=[(T + 90, T + 94)], drop_at=T + 92, oom_at=T + 89,
              sys_stop=stop)
        lines = telemetry.infra_evidence(self.rd.path, util.iso(T + WALL))
        text = "\n".join(lines)
        self.assertIn("engine restarted", text)
        self.assertIn("engine health check failed", text)
        self.assertIn("relay dropped a connection mid-stream", text)
        self.assertIn("out of memory", text)
        self.assertEqual(sum(ln.startswith("engine restarted") for ln in lines), 1)
        block, missing = self.summarize()
        self.check_contract(block, missing)
        self.assertEqual(block["engine_restarts"]["count"], 1)
        self.assertEqual(block["oom_events"], 1)
        self.assertEqual(block["relay_drops"], 1)
        # Counters reset at the restart; the deltas still add up (Prometheus increase semantics).
        self.assertEqual(block["tokens"]["output"], 850)

    def test_window_excludes_old_events(self):
        build(self.rd, drop_at=T + 5, oom_at=T + 3)
        lines = telemetry.infra_evidence(self.rd.path, util.iso(T + WALL), window_s=60)
        self.assertEqual(lines, [])


if __name__ == "__main__":
    unittest.main()
