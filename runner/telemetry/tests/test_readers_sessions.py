import json
import tempfile
import unittest
from pathlib import Path

import helpers
from telemetry import readers, sessions


class MetricsSeriesTest(unittest.TestCase):
    def feed(self, recs, off=0.0):
        s = readers.MetricsSeries(off)
        s.feed(("\n".join(json.dumps(r) for r in recs) + "\n").encode())
        return s

    def test_delta_lines_and_reset(self):
        s = self.feed([
            {"t": 10.0, "full": True, "v": {"c": 100, "g": 0.1}},
            {"t": 11.0, "v": {"c": 150}},
            {"t": 12.0, "v": {}},
            {"t": 13.0, "err": "ConnectionRefusedError: refused"},
            {"t": 14.0, "full": True, "v": {"c": 20, "g": 0.5}},  # restarted: counter reset
            {"t": 15.0, "v": {"c": 30}},
        ])
        self.assertEqual(s.value("c", 12.5), 150)
        self.assertEqual(s.increase("c", 10.0, 15.0), 50 + 20 + 10)
        self.assertEqual(s.max_in("g", 10.0, 15.0), 0.5)
        self.assertEqual(len(s.errors_in(0, 20)), 1)
        self.assertEqual(s.sample_at_or_before(13.5), 12.0)
        self.assertEqual(s.sample_at_or_after(12.5), 14.0)

    def test_incremental_partial_lines(self):
        s = readers.MetricsSeries()
        data = (json.dumps({"t": 1.0, "full": True, "v": {"c": 1}}) + "\n" +
                json.dumps({"t": 2.0, "v": {"c": 2}}) + "\n").encode()
        s.feed(data[:30])
        self.assertEqual(s.samples, [])
        s.feed(data[30:])
        self.assertEqual(s.samples, [1.0, 2.0])
        self.assertEqual(s.latest("c"), 2)

    def test_clock_offset_applied(self):
        s = self.feed([{"t": 100.0, "full": True, "v": {"c": 1}}], off=0.5)
        self.assertEqual(s.samples, [99.5])

    def test_real_window_fixture(self):
        s = readers.MetricsSeries.load(helpers.FIX / "agentmetrics-t10.vllm-metrics.jsonl")
        self.assertEqual(len(s.samples), 32)
        inc = s.increase("vllm:generation_tokens_total", s.samples[0], s.samples[-1])
        self.assertGreater(inc, 0)


class NvidiaTest(unittest.TestCase):
    def test_parse(self):
        with tempfile.NamedTemporaryFile("w", suffix=".csv", delete=False) as f:
            f.write("timestamp, index, power.draw [W], memory.used [MiB], utilization.gpu [%]\n"
                    "2026/11/28 18:03:09.892, 0, 7.50 W, 15350 MiB, 0 %\n"
                    "2026/11/28 18:03:09.899, 1, [N/A], 15366 MiB, 3 %\n"
                    "garbage\n")
        cards = readers.read_nvidia(f.name)
        Path(f.name).unlink()
        self.assertEqual(sorted(cards), [0, 1])
        t, w, mem, ut = cards[0][0]
        self.assertAlmostEqual(t, 1795888989.892, places=3)
        self.assertEqual((w, mem, ut), (7.5, 15350.0, 0.0))
        self.assertIsNone(cards[1][0][1])


class EngineStreamTest(unittest.TestCase):
    def test_backlog_and_live(self):
        rd = helpers.RunDir()
        rd.engine_stream([(rd.t0 + 1, "INFO:     127.0.0.1:1 - \"POST /v1/chat/completions HTTP/1.1\" 200 OK")],
                         backlog=["(APIServer pid=1) INFO 11-28 17:59:00 [loggers.py:1] stats",
                                  "a line without a timestamp"])
        st = readers.EngineStream.load(rd.tdir / "engine-log-stream.txt", 2026)
        bl = [ln for ln in st.lines if ln["src"] == "backlog"]
        self.assertEqual(len(bl), 2)
        self.assertEqual(bl[0]["t"], bl[1]["t"])
        live = [ln for ln in st.lines if ln["src"] == "live"]
        self.assertEqual(live[0]["t"], rd.t0 + 1)
        rd.cleanup()


class SessionTest(unittest.TestCase):
    def test_real_session_fixture(self):
        ss = sessions.load([helpers.FIX / "session-t10.jsonl"])
        self.assertEqual(len(ss), 1)
        s = ss[0]
        kinds = [r["kind"] for r in s["requests"]]
        self.assertEqual(kinds.count("assistant"), 8)
        self.assertEqual(kinds.count("model_usage"), 2)
        self.assertEqual(len(s["tools"]), 7)
        self.assertTrue(all(t["start"] and t["end"] and t["end"] >= t["start"] for t in s["tools"]))
        first = s["requests"][0]
        self.assertEqual(first["input"] + first["cache_read"], first["prompt_tokens_snapshot"])
        self.assertAlmostEqual(first["first_token"] - first["start"], 0.392, places=3)
        tot = sessions.totals([r for r in s["requests"] if r["kind"] == "assistant"])
        self.assertEqual(tot["output"], 71 + 2810 + 62 + 682 + 191 + 730 + 59 + 307)
        self.assertEqual(tot["reasoning"], 7 + 2722 + 5 + 134 + 14)

    def test_subagent_discovery_and_roles(self):
        rd = helpers.RunDir()
        t = rd.t0
        main = rd.session([(t + 1, 0.5, t + 3, 100, 1000, 50, None, "r1")])
        sub = rd.session([(t + 4, 0.2, t + 6, 10, 500, 20, 5, "r2")], name="Scout.jsonl", sub_of=main, role="scout")
        rd.session([(t + 5, 0.2, t + 6, 1, 1, 1, None, "r3")], name="Helper.jsonl", sub_of=sub, role="task")
        (Path(str(main)[:-6]) / "changes.jsonl").write_text('{"op":"x"}\n')
        found = sessions.discover([main])
        self.assertEqual([(d["key"], d["kind"]) for d in found],
                         [("main", "main"), ("Scout", "subagent"), ("Scout/Helper", "subagent")])
        # Passing subagent paths too changes nothing.
        found2 = sessions.discover([main, sub])
        self.assertEqual(len(found2), 3)
        ss = sessions.load([main])
        self.assertEqual([s["role"] for s in ss], [None, "scout", "task"])
        rd.cleanup()

    def test_window_and_warmup(self):
        rd = helpers.RunDir()
        t = rd.t0
        p = rd.session([(t - 30, 0.5, t - 29, 1, 1, 1, None, "w"), (t + 1, 0.5, t + 2, 5, 5, 5, None, "r")])
        summ = sessions.summary(sessions.load([p]), t, t + 10)
        self.assertEqual(summ["run_totals"]["requests"], 1)
        self.assertEqual(summ["before_t0_totals"]["requests"], 1)
        rd.cleanup()


if __name__ == "__main__":
    unittest.main()
