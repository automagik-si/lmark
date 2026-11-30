import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import MagicMock, patch

import arm_runtime
import gate
import probe
import runtime
from tests.test_arm_runtime import FROZEN_ARGV, serve_log

METRICS = """# HELP vllm:spec_decode_num_drafts_total Number of spec decoding drafts.
vllm:spec_decode_num_drafts_total{engine="0",model_name="m"} %(drafts)s
vllm:spec_decode_num_draft_tokens_total{engine="0",model_name="m"} %(draft_tokens)s
vllm:spec_decode_num_accepted_tokens_total{engine="0",model_name="m"} %(accepted)s
vllm:spec_decode_num_accepted_tokens_created{engine="0",model_name="m"} 1.7e+09
vllm:spec_decode_num_accepted_tokens_per_pos_total{engine="0",model_name="m",position="0"} %(first)s
vllm:spec_decode_num_accepted_tokens_per_pos_total{engine="0",model_name="m",position="1"} %(second)s
vllm:num_requests_running{engine="0"} 0.0
"""


class Plan(unittest.TestCase):
    def test_window_order_and_launch_deltas(self):
        probes = probe.load_plan()
        self.assertEqual([item["name"] for item in probes],
                         ["async-on", "dspark", "chunk-1280", "chunk-2048", "kv-offload", "allreduce-pcie-ipc",
                          "dspark-8448", "frozen"])
        env = {item["name"]: item["env"] for item in probes}
        self.assertEqual(env["chunk-2048"], {"BATCH": "2048"})
        self.assertEqual(env["dspark-8448"], {"SPEC": "1", "MAX_LEN": "8448"})
        self.assertEqual(env["frozen"], {})
        self.assertEqual(env["dspark"], arm_runtime.load_arm("dspark")["env"])
        self.assertIn("--async-scheduling", env["async-on"]["EXTRA"].split())
        self.assertNotIn("--no-async-scheduling", env["async-on"]["EXTRA"].split())
        self.assertEqual(env["allreduce-pcie-ipc"], {"VLLM_ALLREDUCE_USE_FLASHINFER_PCIE_IPC": "1"})
        diagnostic = probes[6]
        self.assertEqual((diagnostic["kind"], diagnostic["requests"]["max_tokens"]), ("diagnostic", 1024))
        # Only the diagnostic leaves 262,144 tokens, and it is not an arm.
        for item in probes:
            length = arm_runtime.merged(item["env"])["MAX_LEN"]
            self.assertEqual(length, "8448" if item["name"] == "dspark-8448" else "262144")

    def test_predictions_follow_the_d_plan(self):
        predicted = {item["name"]: probe.prediction(item) for item in probe.load_plan()}
        self.assertEqual((predicted["async-on"]["boots"], predicted["async-on"]["pages_needed"]), (False, 5889))
        self.assertEqual((predicted["chunk-1280"]["boots"], predicted["chunk-1280"]["kv_tokens"]), (True, 266485))
        self.assertEqual((predicted["chunk-2048"]["boots"], predicted["chunk-2048"]["pages_needed"]), (False, 5889))
        self.assertEqual((predicted["frozen"]["boots"], predicted["frozen"]["kv_tokens"]), (True, 277692))
        self.assertFalse(predicted["dspark"]["boots"])
        self.assertFalse(predicted["allreduce-pcie-ipc"]["boots"])
        # Unknown boots stay unknown even where the arithmetic gives a capacity.
        self.assertIsNone(predicted["kv-offload"]["boots"])
        self.assertEqual(predicted["kv-offload"]["kv_tokens"], 277692)
        self.assertIsNone(predicted["dspark-8448"]["boots"])

    def test_a_plan_that_does_not_end_on_the_frozen_launch_is_refused(self):
        plan = json.loads(probe.PLAN.read_text())
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "plan.json"
            for probes in (plan["probes"][:-1], plan["probes"] + plan["probes"][-1:],
                           [plan["probes"][0] | {"env": {}}, plan["probes"][-1]],
                           [plan["probes"][-1] | {"env": {"BATCH": "1280"}}]):
                path.write_text(json.dumps({"probes": probes}))
                with self.assertRaises(ValueError):
                    probe.load_plan(path)


class Readings(unittest.TestCase):
    def test_reading_against_prediction(self):
        kv = {"tokens": 266485, "max_model_len": 262144, "concurrency": 1.02}
        self.assertEqual(probe.reading({"boots": True, "kv_tokens": 266485}, True, kv)["formula"], "exact")
        off = probe.reading({"boots": True, "kv_tokens": 266485}, True, kv | {"tokens": 265000})
        self.assertEqual((off["boot_prediction"], off["formula"], off["kv_tokens_difference"]),
                         ("agrees", "off", -1485))
        self.assertEqual(probe.reading({"boots": False}, False, None)["boot_prediction"], "agrees")
        self.assertEqual(probe.reading({"boots": False}, True, kv)["boot_prediction"], "contradicts")
        self.assertEqual(probe.reading({"boots": True, "kv_tokens": 1}, False, None)["boot_prediction"],
                         "contradicts")
        self.assertEqual(probe.reading({"boots": None}, True, kv)["boot_prediction"], "no prediction")

    def test_acceptance_from_the_engine_counters(self):
        before = probe.spec_metrics(METRICS % dict(drafts=10, draft_tokens=70, accepted=30, first=8, second=6))
        after = probe.spec_metrics(METRICS % dict(drafts=110, draft_tokens=770, accepted=380, first=88, second=66))
        self.assertEqual(before["counters"], {"drafts": 10.0, "draft_tokens": 70.0, "accepted_tokens": 30.0,
                                              "verified_tokens": None})
        self.assertEqual(len(after["lines"]), 6)
        rate = probe.acceptance(before, after)
        self.assertEqual((rate["drafts"], rate["draft_tokens"], rate["accepted_tokens"]), (100.0, 700.0, 350.0))
        self.assertEqual((rate["acceptance_rate"], rate["mean_accepted_per_draft"]), (0.5, 3.5))
        self.assertEqual(rate["per_position_rate"], {"0": 0.8, "1": 0.6})
        empty = probe.spec_metrics("vllm:num_requests_running 0.0\n")
        self.assertIsNone(probe.acceptance(empty, empty)["acceptance_rate"])


class Launches(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name)
        self.probes = {item["name"]: item for item in probe.load_plan()}
        self.stopped = []

    def launch(self, name, outcome, text, argv=None, complete=None, metrics=None):
        memory = MagicMock()
        memory.__enter__.return_value.close.return_value = {"peak_mib_per_card": {"0": 15648, "1": 15664}}
        inactive = MagicMock(returncode=3)
        models = {"data": [{"id": runtime.MODEL, "root": "/models/nvfp4", "max_model_len": 262144}]}
        feed = iter(metrics or ())

        def get(path):
            return json.dumps(models) if path == "/v1/models" else next(feed)

        client = MagicMock()
        client.complete.side_effect = complete
        manifest = {"coding": {key: {"ids": [index]} for index, key in enumerate(probe.dspark_greedy.SLOTS)}}
        targets = {key: [1, 2, 200006] for key in probe.dspark_greedy.SLOTS}
        with (patch.object(arm_runtime, "CardMemory", return_value=memory),
              patch.object(arm_runtime, "start", return_value=0) as start,
              patch.object(arm_runtime, "wait_startup", return_value=(outcome, text)),
              patch.object(arm_runtime, "stop", side_effect=self.stopped.append),
              patch.object(arm_runtime, "queue", return_value={"running": 0.0, "waiting": 0.0}),
              patch.object(arm_runtime, "frozen_manifest", return_value=manifest),
              patch.object(probe, "observed_argv", return_value=argv),
              patch.object(probe.dspark_greedy, "w48_targets", return_value=targets),
              patch.object(probe.subprocess, "run", return_value=inactive),
              patch.object(gate, "VLLM", return_value=client),
              patch.object(runtime, "get", side_effect=get)):
            record = probe.launch_probe(self.output, self.probes[name], gate)
            self.assertEqual(start.call_args.args[0], "d-probe")
            self.assertEqual(start.call_args.args[2], arm_runtime.merged(self.probes[name]["env"]))
        self.assertEqual(json.loads((self.output / f"{name}.json").read_text())["status"], "complete")
        return record

    def test_a_refused_launch_records_the_refusal_and_is_stopped(self):
        text = "\n".join(serve_log().splitlines()[:2]) + (
            "\n(EngineCore pid=2) ERROR ValueError: To serve at least one request with the model's max seq len "
            "(262144), (5.74 GiB KV cache is needed. the estimated maximum model length is 237696.\n"
            "RuntimeError: EngineCore failed to start.\n")
        record = self.launch("async-on", "failed", text)
        self.assertEqual((record["booted"], record["outcome"], record["startup_kv_line"]), (False, "failed", None))
        self.assertIn("estimated maximum model length is 237696", record["refusal"][0])
        self.assertEqual(record["reading"]["boot_prediction"], "agrees")
        self.assertEqual(record["memory"]["peak_mib_per_card"], {"0": 15648, "1": 15664})
        self.assertIn("--async-scheduling", record["expected_argv"])
        self.assertIsNone(record["argv_matches_expected"])
        self.assertTrue(record["effective_config_sha256"])
        self.assertEqual(self.stopped, ["d-probe"])
        self.assertIn("not a D result", record["label"])

    def test_a_booted_launch_records_the_kv_line_argv_and_config(self):
        argv = arm_runtime.launch_argv(arm_runtime.merged({"BATCH": "1280"}))
        record = self.launch("chunk-1280", "ready", serve_log(), argv=argv)
        self.assertEqual(record["startup_kv_line"],
                         "266,485 tokens, Maximum concurrency for 262,144 tokens per request: 1.02x")
        self.assertEqual(record["reading"], {"predicted_boots": True, "booted": True, "boot_prediction": "agrees",
                                             "predicted_kv_tokens": 266485, "kv_tokens": 266485,
                                             "kv_tokens_difference": 0, "formula": "exact"})
        self.assertTrue(record["argv_matches_expected"])
        self.assertEqual(arm_runtime.argv_delta(FROZEN_ARGV, record["process_argv"])["changed"],
                         {"--max-num-batched-tokens": ["1024", "1280"]})
        self.assertNotIn("requests", record)
        self.assertEqual(self.stopped, ["d-probe"])
        with self.assertRaises(FileExistsError):
            self.launch("chunk-1280", "ready", serve_log(), argv=argv)

    def test_the_diagnostic_reads_acceptance_and_never_claims_the_greedy_check(self):
        steps = [dict(drafts=n * 100, draft_tokens=n * 700, accepted=n * 350, first=n * 80, second=n * 60)
                 for n in range(6)]
        metrics = [METRICS % steps[0]] + [METRICS % steps[n] for n in range(6) for _ in (0, 1)][1:-1] + [
            METRICS % steps[5]]

        def complete(ids, cap):
            self.assertEqual(cap, 1024)
            return {"token_ids": [1, 2, 200006], "finish_reason": "stop"}

        record = self.launch("dspark-8448", "ready", serve_log(
            "140,536 tokens, Maximum concurrency for 8,448 tokens per request: 16.64x",
            speculative="SpeculativeConfig(method='dspark')"), complete=complete, metrics=metrics)
        self.assertEqual(tuple(record["requests"]), probe.dspark_greedy.SLOTS)
        self.assertEqual(record["acceptance"]["acceptance_rate"], 0.5)
        self.assertEqual(record["acceptance"]["drafts"], 500.0)
        self.assertEqual(record["requests"]["csv"]["acceptance"]["mean_accepted_per_draft"], 3.5)
        self.assertTrue(record["requests"]["csv"]["w48_prefix"]["match"])
        self.assertIn("not a D arm", record["label"])
        self.assertEqual(self.stopped, ["d-probe"])

    def test_a_request_the_drafter_cannot_serve_is_a_reading(self):
        def complete(ids, cap):
            raise ValueError("vLLM returned 500: EngineDeadError")

        record = self.launch("dspark-8448", "ready", serve_log(), complete=complete,
                             metrics=[METRICS % dict(drafts=0, draft_tokens=0, accepted=0, first=0, second=0)] * 2)
        self.assertEqual(record["status"], "complete")
        self.assertIn("intervals: ValueError", record["diagnostic_error"])
        self.assertEqual(list(record["requests"]), ["intervals"])
        self.assertEqual(self.stopped, ["d-probe"])


if __name__ == "__main__":
    unittest.main()
