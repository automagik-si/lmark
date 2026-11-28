"""serving/inkling-relay.py against a local fake engine (--upstream-tcp): request records with timing and usage,
drops, aborts, the stats file, and a clean SIGTERM. No model, no container."""
import http.client
import importlib.util
import json
import os
import signal
import socket
import socketserver
import struct
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path

import helpers

RELAY = helpers.REPO / "serving" / "inkling-relay.py"


def load_relay_module():
    spec = importlib.util.spec_from_file_location("inkling_relay", RELAY)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def chunk(b):
    return b"%x\r\n" % len(b) + b + b"\r\n"


class FakeEngine(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


class Handler(socketserver.BaseRequestHandler):
    def handle(self):
        sock = self.request
        buf = b""
        while True:
            while b"\r\n\r\n" not in buf:
                d = sock.recv(65536)
                if not d:
                    return
                buf += d
            head, _, buf = buf.partition(b"\r\n\r\n")
            lines = head.decode().split("\r\n")
            method, path = lines[0].split(" ")[:2]
            cl = 0
            for ln in lines[1:]:
                k, _, v = ln.partition(":")
                if k.lower() == "content-length":
                    cl = int(v)
            while len(buf) < cl:
                buf += sock.recv(65536)
            buf = buf[cl:]
            try:
                if path == "/v1/models":
                    body = b'{"data":[{"id":"m"}]}'
                    sock.sendall(b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n"
                                 % len(body) + body)
                    continue
                sock.sendall(b"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n"
                             b"Transfer-Encoding: chunked\r\n\r\n")
                time.sleep(0.2)  # prefill
                sock.sendall(chunk(b'data: {"id":"chatcmpl-abc","choices":[{"delta":{"role":"assistant"}}]}\n\n'))
                if path == "/drop":
                    sock.shutdown(socket.SHUT_RDWR)
                    sock.close()
                    return
                if path == "/slow":
                    for _ in range(100):
                        time.sleep(0.05)
                        sock.sendall(chunk(b'data: {"choices":[{"delta":{"content":"x"}}]}\n\n'))
                    return
                for _ in range(3):
                    time.sleep(0.02)
                    sock.sendall(chunk(b'data: {"choices":[{"delta":{"content":"tok"}}]}\n\n'))
                sock.sendall(chunk(b'data: {"id":"chatcmpl-abc","choices":[],"usage":{"prompt_tokens":120,'
                                   b'"total_tokens":123,"completion_tokens":3,"prompt_tokens_details":'
                                   b'{"cached_tokens":100},"completion_tokens_details":{"reasoning_tokens":1}}}\n\n'))
                sock.sendall(chunk(b"data: [DONE]\n\n") + b"0\r\n\r\n")
            except OSError:
                return


class RelayInProcess(unittest.TestCase):
    def setUp(self):
        self.mod = load_relay_module()
        self.tmp = tempfile.TemporaryDirectory()
        d = Path(self.tmp.name)
        self.log_path, self.stats_path = d / "relay.jsonl", d / "relay.stats"
        self.engine = FakeEngine(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.engine.serve_forever, daemon=True).start()
        self.events = []
        self.cond = threading.Condition()
        mod = self.mod
        orig = mod.Log.write
        test = self

        def write(log, ev, **fields):
            orig(log, ev, **fields)
            with test.cond:
                test.events.append(dict(fields, ev=ev))
                test.cond.notify_all()

        mod.Log.write = write
        self.relay = mod.Relay(0, 0, str(self.log_path), str(self.stats_path),
                               "127.0.0.1:%d" % self.engine.server_address[1])
        import asyncio
        self.loop = asyncio.new_event_loop()
        self.thread = threading.Thread(target=self.loop.run_until_complete, args=(self.relay.run(),), daemon=True)
        self.thread.start()
        self.wait_for(lambda: any(e["ev"] == "relay_start" for e in self.events))
        self.port = self.relay.port
        self.orig = orig

    def tearDown(self):
        if self.relay.stop is not None and self.thread.is_alive():
            self.loop.call_soon_threadsafe(self.relay.stop.set)
            self.thread.join(10)
        self.loop.close()
        self.mod.Log.write = self.orig
        self.engine.shutdown()
        self.engine.server_close()
        self.tmp.cleanup()

    def wait_for(self, pred, timeout=10):
        with self.cond:
            ok = self.cond.wait_for(pred, timeout)
        self.assertTrue(ok, "timed out; events: %s" % [e["ev"] for e in self.events])

    def of(self, ev):
        return [e for e in self.events if e["ev"] == ev]

    def test_stream_and_keepalive(self):
        c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
        body = json.dumps({"stream": True}).encode()
        c.request("POST", "/v1/chat/completions", body=body, headers={"Content-Type": "application/json"})
        r = c.getresponse()
        data = r.read()
        self.assertIn(b"[DONE]", data)
        c.request("GET", "/v1/models")
        self.assertEqual(c.getresponse().read(), b'{"data":[{"id":"m"}]}')
        self.wait_for(lambda: len(self.of("req")) == 2)
        c.close()
        self.wait_for(lambda: len(self.of("close")) == 1)
        post, get = self.of("req")
        self.assertEqual((post["method"], post["path"], post["status"]), ("POST", "/v1/chat/completions", 200))
        self.assertEqual(post["id"], "chatcmpl-abc")
        self.assertEqual(post["usage"], {"prompt_tokens": 120, "completion_tokens": 3, "cached_tokens": 100,
                                         "reasoning_tokens": 1, "total_tokens": 123})
        self.assertTrue(post["sse_done"])
        self.assertEqual(post["req_body"], len(body))
        self.assertGreaterEqual(post["t_first_body"] - post["t_resp"], 0.15)  # headers came before prefill ended
        self.assertLess(post["t_resp"] - post["t_start"], 0.15)
        self.assertGreaterEqual(post["t_end"], post["t_first_body"])
        self.assertEqual((get["method"], get["status"], get["resp_body"]), ("GET", 200, 21))
        close = self.of("close")[0]
        self.assertEqual((close["side"], close["mid_response"], close["reqs"]), ("client", False, 2))
        self.assertEqual(self.of("drop") + self.of("abort"), [])

    def test_server_closes_mid_stream_is_drop(self):
        c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
        c.request("POST", "/drop", body=b"{}")
        r = c.getresponse()
        with self.assertRaises(http.client.IncompleteRead):
            r.read()
        self.wait_for(lambda: len(self.of("drop")) == 1)
        d = self.of("drop")[0]
        self.assertEqual(d["side"], "server")
        self.assertEqual(d["req"]["path"], "/drop")
        self.assertFalse(d["req"]["complete"])
        self.assertIsNotNone(d["req"]["t_first_body"])
        c.close()

    def test_client_closes_mid_stream_is_abort(self):
        s = socket.create_connection(("127.0.0.1", self.port))
        s.sendall(b"POST /slow HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n{}")
        got = b""
        while b'"role"' not in got:
            got += s.recv(65536)
        s.close()
        self.wait_for(lambda: len(self.of("abort")) == 1)
        a = self.of("abort")[0]
        self.assertEqual(a["side"], "client")
        self.assertEqual(self.of("drop"), [])

    def test_stats_file(self):
        c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
        c.request("GET", "/v1/models")
        c.getresponse().read()
        self.wait_for(lambda: len(self.of("req")) == 1)
        raw = self.stats_path.read_bytes()
        self.assertEqual(raw[:8], b"IRLYSTA1")
        st = self.mod.decode_stats(raw)
        self.assertEqual(st["pid"], os.getpid())
        self.assertEqual((st["conns_total"], st["conns_active"], st["reqs_total"]), (1, 1, 1))
        self.assertGreater(st["bytes_up"], 0)
        self.assertGreater(st["bytes_down"], 0)
        c.close()


class RelaySubprocess(unittest.TestCase):
    def test_sigterm_logs_shutdown(self):
        tmp = tempfile.TemporaryDirectory()
        d = Path(tmp.name)
        engine = FakeEngine(("127.0.0.1", 0), Handler)
        threading.Thread(target=engine.serve_forever, daemon=True).start()
        p = subprocess.Popen([sys.executable, str(RELAY), "0", "0", "--log", str(d / "r.jsonl"), "--stats",
                              str(d / "r.stats"), "--upstream-tcp", "127.0.0.1:%d" % engine.server_address[1]],
                             stdout=subprocess.PIPE, text=True)
        line = p.stdout.readline()
        port = int(line.split()[1].split(":")[1])
        c = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        c.request("GET", "/v1/models")
        c.getresponse().read()
        p.send_signal(signal.SIGTERM)
        self.assertEqual(p.wait(timeout=15), 0)
        evs = [json.loads(x) for x in (d / "r.jsonl").read_text().splitlines()]
        kinds = [e["ev"] for e in evs]
        self.assertEqual(kinds[0], "relay_start")
        self.assertIn("req", kinds)
        self.assertIn("relay_stopping", kinds)
        self.assertEqual(kinds[-1], "relay_stop")
        close = [e for e in evs if e["ev"] == "close"][0]
        self.assertEqual(close["side"], "relay")
        self.assertFalse(close["mid_response"])
        # A restarted relay records the previous instance's counters.
        p2 = subprocess.Popen([sys.executable, str(RELAY), "0", "0", "--log", str(d / "r.jsonl"), "--stats",
                               str(d / "r.stats"), "--upstream-tcp", "127.0.0.1:1"], stdout=subprocess.PIPE, text=True)
        p2.stdout.readline()
        p2.send_signal(signal.SIGTERM)
        p2.wait(timeout=15)
        evs = [json.loads(x) for x in (d / "r.jsonl").read_text().splitlines()]
        starts = [e for e in evs if e["ev"] == "relay_start"]
        self.assertEqual(starts[1]["prev"]["pid"], p.pid)
        self.assertEqual(starts[1]["prev"]["reqs_total"], 1)
        c.close()
        engine.shutdown()
        engine.server_close()
        p.stdout.close()
        p2.stdout.close()
        tmp.cleanup()


if __name__ == "__main__":
    unittest.main()
