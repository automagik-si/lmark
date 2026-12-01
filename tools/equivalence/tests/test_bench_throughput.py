#!/usr/bin/env python3
"""Offline unit tests for RFC-0060 bench_throughput.py and C200 arm specs."""
from __future__ import annotations

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import sys
import tempfile
import threading
import time
import unittest

HERE = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(HERE))

import bench_throughput as bt
import capacity


class _MockOpenAIHandler(BaseHTTPRequestHandler):
    seen_salts: list[str] = []
    seen_efforts: list[str | None] = []
    draft_tokens = 0
    accepted_tokens = 0
    drafts = 0
    lock = threading.Lock()

    def log_message(self, format, *args):
        return

    def do_GET(self):
        if self.path == "/metrics":
            with self.lock:
                body = (
                    f'vllm:spec_decode_num_drafts{{model="x"}} {self.drafts}\n'
                    f'vllm:spec_decode_num_draft_tokens{{model="x"}} {self.draft_tokens}\n'
                    f'vllm:spec_decode_num_accepted_tokens{{model="x"}} {self.accepted_tokens}\n'
                    'vllm:num_preemptions{model="x"} 0\n'
                    'vllm:num_requests_running{model="x"} 0\n'
                    'vllm:num_requests_waiting{model="x"} 0\n'
                ).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.end_headers()
            self.wfile.write(body)
            return
        self.send_response(404)
        self.end_headers()

    def do_POST(self):
        if self.path != "/v1/chat/completions":
            self.send_response(404)
            self.end_headers()
            return
        length = int(self.headers.get("Content-Length", "0"))
        req = json.loads(self.rfile.read(length).decode("utf-8"))
        with self.lock:
            if "cache_salt" in req:
                _MockOpenAIHandler.seen_salts.append(req["cache_salt"])
            _MockOpenAIHandler.seen_efforts.append(req.get("reasoning_effort"))
            _MockOpenAIHandler.drafts += 10
            _MockOpenAIHandler.draft_tokens += 70
            _MockOpenAIHandler.accepted_tokens += 28
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        max_toks = min(int(req.get("max_tokens", 16)), 12)
        for i in range(max_toks):
            chunk = {
                "id": "cmpl-test",
                "choices": [{"index": 0, "delta": {"content": f"t{i} "}, "finish_reason": None}],
            }
            self.wfile.write(f"data: {json.dumps(chunk)}\n\n".encode("utf-8"))
            self.wfile.flush()
            time.sleep(0.02)
        final = {
            "id": "cmpl-test",
            "choices": [{"index": 0, "delta": {}, "finish_reason": "length"}],
            "usage": {"prompt_tokens": 4000, "completion_tokens": max_toks * 2},
        }
        self.wfile.write(f"data: {json.dumps(final)}\n\n".encode("utf-8"))
        self.wfile.write(b"data: [DONE]\n\n")
        self.wfile.flush()


class BenchThroughputTests(unittest.TestCase):
    def test_prompt_bundle_distinct_realistic_prompts(self):
        bundle = bt.build_prompt_bundle(short_count=16, long_count=2)
        self.assertEqual(len(bundle["short"]), 16)
        self.assertEqual(len(bundle["long"]), 2)
        short_hashes = {p["sha256"] for p in bundle["short"]}
        long_hashes = {p["sha256"] for p in bundle["long"]}
        self.assertEqual(len(short_hashes), 16)
        self.assertEqual(len(long_hashes), 2)
        self.assertTrue(all(p["chars"] > 10000 for p in bundle["short"]))
        self.assertTrue(all(p["chars"] > 200000 for p in bundle["long"]))

    def test_nvidia_smi_parsing_and_summary(self):
        samples = [
            bt.parse_nvidia_smi_line("0, 95.0, 165.0, 2535, 9001, 98, 65, 15100, 0x0000000000000000", 1.0),
            bt.parse_nvidia_smi_line("1, 102.0, 165.0, 2550, 9001, 99, 68, 15120, 0x0000000000000004", 1.0),
            bt.parse_nvidia_smi_line("0, 115.0, 165.0, 2600, 9001, 100, 67, 15200, 0x0000000000000000", 1.2),
            bt.parse_nvidia_smi_line("1, 120.0, 165.0, 2600, 9001, 100, 70, 15220, 0x0000000000000004", 1.2),
        ]
        summary = bt.summarize_gpu_samples([s for s in samples if s is not None], 0.9, 1.5)
        self.assertEqual(summary["cards"]["0"]["power_w_mean"], 105.0)
        self.assertEqual(summary["cards"]["1"]["power_w_max"], 120.0)
        self.assertEqual(summary["cards"]["1"]["throttle_reason_counts"], {"sw_power_cap": 2})
        self.assertAlmostEqual(summary["total_power_w_mean"], 216.0)

    def test_engine_log_delta_parser(self):
        sample = (
            "INFO Running: 4 reqs, Waiting: 2 reqs, GPU KV cache usage: 42.5%\n"
            "INFO Running: 4 reqs, Waiting: 4 reqs, GPU KV cache usage: 68.1%\n"
            "WARNING Sequence group preempted due to KV pressure\n"
        )
        parsed = bt.parse_engine_log_delta(sample)
        self.assertEqual(parsed["peak_running"], 4)
        self.assertEqual(parsed["peak_waiting"], 4)
        self.assertEqual(parsed["peak_kv_pct"], 68.1)
        self.assertEqual(parsed["preemption_log_lines"], 1)
        self.assertEqual(parsed["oom_count"], 0)

    def test_live_mock_server_concurrent_streams(self):
        _MockOpenAIHandler.seen_salts = []
        _MockOpenAIHandler.seen_efforts = []
        _MockOpenAIHandler.draft_tokens = 0
        _MockOpenAIHandler.accepted_tokens = 0
        _MockOpenAIHandler.drafts = 0
        server = ThreadingHTTPServer(("127.0.0.1", 0), _MockOpenAIHandler)
        port = server.server_address[1]
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory() as tmp:
                out_json = Path(tmp) / "out.json"
                rc = bt.main(
                    [
                        "--arm",
                        "mock-arm",
                        "--base-url",
                        f"http://127.0.0.1:{port}",
                        "--short-levels",
                        "1,4",
                        "--long-levels",
                        "none",
                        "--repeats",
                        "2",
                        "--max-tokens",
                        "10",
                        "--no-gpu-sampler",
                        "--output",
                        str(out_json),
                    ]
                )
                self.assertEqual(rc, 0)
                data = json.loads(out_json.read_text())
                self.assertEqual(len(data["matrix"]), 2)
                c4 = data["matrix"][1]
                self.assertEqual(c4["level"], 4)
                self.assertEqual(c4["summary"]["failed_streams_total"], 0)
                self.assertGreater(c4["summary"]["batch_total_tps_median"], 0.0)
                self.assertGreater(c4["summary"]["steady_decode_tps_median"], 0.0)
                self.assertAlmostEqual(c4["summary"]["acceptance_rate_median"], 0.4, places=3)
                # 1*2 + 4*2 = 10 distinct cache_salts
                self.assertEqual(len(_MockOpenAIHandler.seen_salts), 10)
                self.assertEqual(len(set(_MockOpenAIHandler.seen_salts)), 10)
                self.assertTrue(all(e == "high" for e in _MockOpenAIHandler.seen_efforts))
        finally:
            server.shutdown()
            server.server_close()

    def test_c200_arm_specs_match_capacity_arithmetic(self):
        for seqs in (16, 12, 8):
            path = HERE / "arms-w60" / f"dspark-c200-seqs{seqs}.json"
            spec = json.loads(path.read_text())
            self.assertEqual(spec["env"]["MAX_LEN"], "200000")
            self.assertEqual(spec["env"]["MAX_SEQS"], str(seqs))
            kv_bytes = int(spec["env"]["KV_BYTES"])
            pred = capacity.predict(
                200000,
                batched_tokens=1024,
                async_scheduling=False,
                kv_bytes=kv_bytes,
                dspark=True,
                conv_tail=True,
                conv_tail_fix=True,
            )
            mem = capacity.predict_memory(kv_bytes, max_seqs=seqs, conv_tail=True)
            self.assertTrue(pred["boots"])
            self.assertEqual(pred["pages_needed"], spec["predictions"]["pages_needed"])
            self.assertEqual(pred["pool_pages"], spec["predictions"]["pool_pages"])
            self.assertEqual(pred["kv_tokens"], spec["predictions"]["kv_tokens"])
            self.assertTrue(mem["fits"])
            self.assertEqual(mem["headroom_mib"], spec["predictions"]["headroom_mib"])


if __name__ == "__main__":
    unittest.main()
