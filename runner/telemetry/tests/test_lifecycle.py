"""start / progress / stop / summarize with the real collector processes in local mode (LMARK_TELEMETRY_REMOTE=local):
a fake engine serving /metrics, a fake nvidia-smi, a temporary engine log and relay log. No container, no model."""
import http.server
import json
import os
import tempfile
import threading
import time
import unittest
from pathlib import Path

import helpers
import telemetry
from telemetry import util

FAKE_SMI = r'''#!/usr/bin/env python3
import sys, time, datetime
every = float(sys.argv[sys.argv.index("-lms") + 1]) / 1000.0
print("timestamp, index, power.draw [W], memory.used [MiB], utilization.gpu [%]", flush=True)
while True:
    d = datetime.datetime.now(datetime.timezone.utc).strftime("%Y/%m/%d %H:%M:%S.%f")[:-3]
    print("%s, 0, 50.00 W, 15000 MiB, 1 %%" % d, flush=True)
    print("%s, 1, 30.00 W, 15000 MiB, 1 %%" % d, flush=True)
    time.sleep(every)
'''


class FakeMetrics(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    count = 0
    gen = 1000
    event = None
    want = 5

    def do_GET(self):
        cls = type(self)
        cls.count += 1
        cls.gen += 7
        body = ("# HELP x\nvllm:generation_tokens_total{engine=\"0\",model_name=\"m\"} %d\n"
                "vllm:prompt_tokens_total{engine=\"0\",model_name=\"m\"} 5000\n"
                "vllm:num_requests_running{engine=\"0\",model_name=\"m\"} 0\n"
                "vllm:num_requests_waiting{engine=\"0\",model_name=\"m\"} 0\n"
                "vllm:kv_cache_usage_perc{engine=\"0\",model_name=\"m\"} 0.0\n"
                "vllm:num_preemptions_total{engine=\"0\",model_name=\"m\"} 0\n"
                "vllm:generation_tokens_created{engine=\"0\",model_name=\"m\"} 1.7e9\n"
                "vllm:cache_config_info{block_size=\"8\",engine=\"0\",model_name=\"m\"} 1.0\n"
                "http_requests_total{handler=\"/v1/chat/completions\",method=\"POST\",status=\"2xx\"} 3\n"
                "process_start_time_seconds 1795880000.5\n" % cls.gen).encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
        if cls.count >= cls.want and cls.event is not None:
            cls.event.set()

    def log_message(self, *a):
        pass


class Lifecycle(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        d = Path(self.tmp.name)
        smi = d / "nvidia-smi"
        smi.write_text(FAKE_SMI)
        smi.chmod(0o755)
        self.engine_log = d / "engine.log"
        self.engine_log.write_text("(APIServer pid=1) INFO 11-28 10:00:00 [x.py:1] before start\n")
        self.relay_log = d / "relay.jsonl"
        self.relay_log.write_text(json.dumps({"ev": "relay_start", "t": time.time() - 100, "pid": 1}) + "\n")
        FakeMetrics.event = threading.Event()
        FakeMetrics.count = 0
        self.http = http.server.ThreadingHTTPServer(("127.0.0.1", 0), FakeMetrics)
        threading.Thread(target=self.http.serve_forever, daemon=True).start()
        self.env = {"LMARK_TELEMETRY_REMOTE": "local", "LMARK_NVIDIA_SMI": str(smi),
                    "LMARK_ENGINE_PORT": str(self.http.server_address[1]), "LMARK_ENGINE_LOG": str(self.engine_log),
                    "LMARK_ENGINE_UNIT": "lmark-test-nonexistent.service", "LMARK_SCRAPE_EVERY_S": "0.2",
                    "LMARK_GPU_EVERY_MS": "200", "LMARK_RELAY_LOG": str(self.relay_log),
                    "LMARK_RELAY_STATS": str(d / "relay.stats"), "LMARK_HOST_KERNEL_LOG": "off"}
        self.old = {k: os.environ.get(k) for k in self.env}
        os.environ.update(self.env)
        self.rd = helpers.RunDir(time.time())

    def tearDown(self):
        for k, v in self.old.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        self.http.shutdown()
        self.http.server_close()
        self.rd.cleanup()
        self.tmp.cleanup()

    def test_start_progress_stop_summarize(self):
        h = telemetry.start(self.rd.path, "test/1")
        t0 = time.time()
        with open(self.engine_log, "a") as f:
            f.write('INFO:     127.0.0.1:1 - "POST /v1/chat/completions HTTP/1.1" 200 OK\n')
        with open(self.relay_log, "a") as f:
            f.write(json.dumps({"ev": "open", "t": t0, "c": 1, "peer": 5}) + "\n")
        self.assertTrue(FakeMetrics.event.wait(15), "the scraper did not reach the fake engine")
        p1 = telemetry.progress(h)
        self.assertIsNotNone(p1["engine_generation_tokens"])
        self.assertEqual(p1["engine_requests_running"], 0)
        self.assertEqual(p1["engine_prompt_tokens"], 5000)
        self.assertEqual(p1["engine_kv_usage"], 0.0)
        FakeMetrics.want = FakeMetrics.count + 2
        FakeMetrics.event.clear()
        self.assertTrue(FakeMetrics.event.wait(15))
        p2 = telemetry.progress(h)
        self.assertGreater(p2["engine_generation_tokens"], p1["engine_generation_tokens"])
        t_end = time.time()
        telemetry.stop(h)
        meta = util.read_json(self.rd.tdir / "collectors.json")
        self.assertEqual(sorted(meta["procs"]), ["engine_log", "engine_scraper", "gpu_sampler"])
        self.assertIsNotNone(meta["stopped"])
        for name, p in h.procs.items():
            self.assertIsNotNone(p.poll(), name)
        lines = (self.rd.tdir / "vllm-metrics.jsonl").read_text().splitlines()
        recs = [json.loads(x) for x in lines]
        self.assertEqual(recs[0].get("src"), "start-probe")
        self.assertEqual(recs[-1].get("src"), "stop-probe")
        self.assertTrue(any(r.get("kind") == "header" for r in recs))
        self.assertNotIn("vllm:generation_tokens_created", json.dumps(recs))
        stream = (self.rd.tdir / "engine-log-stream.txt").read_text()
        self.assertIn("before start", stream)
        self.assertIn("POST /v1/chat/completions", stream)
        relay = (self.rd.ldir / "relay.log").read_text()
        self.assertIn('"open"', relay)
        self.assertNotIn("relay_start", relay)  # only what was written after start()
        csv = (self.rd.tdir / "nvidia-smi.csv").read_text().splitlines()
        self.assertGreater(len(csv), 2)
        # Summarize over the window with a session that made no request (an idle window).
        self.rd.t0 = t0
        s = self.rd.session([])
        block, missing = telemetry.summarize(self.rd.path, util.iso(t0), util.iso(t_end), [s])
        self.assertEqual(helpers.validate(block, helpers.schema()), [])
        fields = {m["field"] for m in missing}
        for n in helpers.nulls(block):
            self.assertIn("telemetry." + n, fields)
        # The fake engine reports 3 POSTs all along and the count never moves: exclusive.
        self.assertTrue(block["exclusive"])
        self.assertEqual(block["requests"]["count"], 0)
        self.assertIsNotNone(block["energy"]["card_j"])
        self.assertEqual(block["engine_restarts"]["count"], 0)
        self.assertGreater(block["tokens"]["output"], 0)  # the fake counter moved: engine counts, session 0
        c = [x for x in block["cross_checks"] if x["field"] == "tokens.output"][0]
        self.assertGreater(c["difference"], 0)
        self.assertEqual(telemetry.infra_evidence(self.rd.path, util.iso(t_end)), [])


if __name__ == "__main__":
    unittest.main()
