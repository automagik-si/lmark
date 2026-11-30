import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import MagicMock, patch

import arm_runtime
import gate
import probe
import runtime
from tests.test_arm_runtime import FIXED, FIXED_KV, FROZEN_ARGV, fix_lines, serve_log, worker

METRICS = """# HELP vllm:spec_decode_num_drafts_total Number of spec decoding drafts.
vllm:spec_decode_num_drafts_total{engine="0",model_name="m"} %(drafts)s
vllm:spec_decode_num_draft_tokens_total{engine="0",model_name="m"} %(draft_tokens)s
vllm:spec_decode_num_accepted_tokens_total{engine="0",model_name="m"} %(accepted)s
vllm:spec_decode_num_accepted_tokens_created{engine="0",model_name="m"} 1.7e+09
vllm:spec_decode_num_accepted_tokens_per_pos_total{engine="0",model_name="m",position="0"} %(first)s
vllm:spec_decode_num_accepted_tokens_per_pos_total{engine="0",model_name="m",position="1"} %(second)s
vllm:num_requests_running{engine="0"} 0.0
"""

TIMING = """vllm:request_decode_time_seconds_sum{engine="0",model_name="m"} %(decode)s
vllm:request_decode_time_seconds_count{engine="0",model_name="m"} %(count)s
vllm:request_prefill_time_seconds_sum{engine="0",model_name="m"} %(prefill)s
vllm:inter_token_latency_seconds_count{engine="0",model_name="m"} %(intervals)s
vllm:generation_tokens_total{engine="0",model_name="m"} %(tokens)s
vllm:generation_tokens_created{engine="0",model_name="m"} 1.7e+09
"""
DIAG = Path(probe.__file__).resolve().parent / "arms" / "dspark-diag-window.json"
FIT = Path(probe.__file__).resolve().parent / "arms" / "dspark-fit-window.json"
ROUTE_C = Path(probe.__file__).resolve().parent / "arms" / "dspark-route-c-window.json"
ROUTE_C_FIX = Path(probe.__file__).resolve().parent / "arms" / "dspark-route-c-fix-window.json"


def run(name, tokens, rate, wall):
    rows = {key: {"tokens": list(tokens), "wall_seconds": wall, "timing": {"decode_tokens_per_s": rate}}
            for key in probe.dspark_greedy.SLOTS}
    return {"probe": {"name": name}, "requests": rows}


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

    def test_diagnostic_plan_changes_only_length_kv_budget_and_the_drafter(self):
        probes = probe.load_plan(DIAG)
        self.assertEqual([(item["name"], item["kind"]) for item in probes],
                         [("nospec-8448", "diagnostic"), ("dspark-8448", "diagnostic"), ("frozen", "frozen")])
        plain, drafter, frozen = probes
        self.assertEqual(plain["env"], {"MAX_LEN": "8448", "KV_BYTES": "2000000000"})
        self.assertEqual(drafter["env"], plain["env"] | {"SPEC": "1"})
        self.assertEqual((plain["requests"]["max_tokens"], drafter["requests"]["max_tokens"]), (1024, 1024))
        self.assertEqual(drafter["compare_with"], "nospec-8448")
        delta = arm_runtime.argv_delta(arm_runtime.launch_argv(arm_runtime.merged(plain["env"])),
                                       arm_runtime.launch_argv(arm_runtime.merged(drafter["env"])))
        self.assertEqual(delta, {"removed": {}, "changed": {},
                                 "added": {"--speculative-config": arm_runtime.SPEC_CONFIG}})
        against_frozen = arm_runtime.argv_delta(FROZEN_ARGV, arm_runtime.launch_argv(arm_runtime.merged(plain["env"])))
        self.assertEqual(against_frozen, {"removed": {}, "added": {}, "changed": {
            "--max-model-len": ["262144", "8448"], "--kv-cache-memory-bytes": ["5600000000", "2000000000"]}})
        # The exit restores and verifies; it sends no request.
        self.assertEqual((frozen["env"], frozen["admission"]), ({}, False))
        self.assertEqual(probe.prediction(frozen)["kv_tokens"], 277692)

    def test_a_comparison_must_name_an_earlier_probe(self):
        plan = json.loads(DIAG.read_text())
        plan["probes"][0]["compare_with"] = "dspark-8448"
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "plan.json"
            path.write_text(json.dumps(plan))
            with self.assertRaises(ValueError):
                probe.load_plan(path)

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

    def test_timing_is_the_difference_of_the_engine_sums_around_one_request(self):
        before = TIMING % dict(decode=10.0, count=3, prefill=1.0, intervals=300, tokens=303)
        after = TIMING % dict(decode=30.46, count=4, prefill=1.5, intervals=1323, tokens=1327)
        row = probe.timing(before, after, 1024)
        self.assertAlmostEqual(row["decode_seconds"], 20.46)
        self.assertAlmostEqual(row["decode_tokens_per_s"], 50.0)
        self.assertEqual((row["requests"], row["decode_intervals"], row["generation_tokens"], row["prefill_seconds"]),
                         (1.0, 1023.0, 1024.0, 0.5))
        self.assertIsNone(row["first_token_seconds"])
        self.assertIn("/metrics", row["source"])
        missing = probe.timing("", "", 1024)
        self.assertEqual((missing["decode_seconds"], missing["decode_tokens_per_s"]), (None, None))

    def test_two_launches_compare_token_by_token_and_by_decode_speed(self):
        same = probe.compare_runs(run("nospec-8448", [5, 6, 7], 40.0, 30.0), run("dspark-8448", [5, 6, 7], 100.0, 15.0))
        self.assertEqual((same["target"], same["emitted"], same["verdict"]), ("nospec-8448", "dspark-8448", "pass"))
        self.assertEqual(same["decode_speed_ratio"], {"values": [2.5] * 5, "min": 2.5, "max": 2.5, "median": 2.5})
        self.assertEqual(same["prompts"]["csv"]["wall_ratio"], 2.0)
        drafter = run("dspark-8448", [5, 6, 7], 100.0, 15.0)
        drafter["requests"]["csv"]["tokens"] = [5, 9, 7]
        drafter["requests"]["cents"]["timing"]["decode_tokens_per_s"] = 60.0
        differs = probe.compare_runs(run("nospec-8448", [5, 6, 7], 40.0, 30.0), drafter)
        self.assertEqual(differs["verdict"], "fail")
        self.assertEqual((differs["prompts"]["csv"]["first_difference"], differs["prompts"]["csv"]["target_token"],
                          differs["prompts"]["csv"]["emitted_token"]), (1, 6, 9))
        self.assertEqual((differs["decode_speed_ratio"]["min"], differs["decode_speed_ratio"]["median"]), (1.5, 2.5))
        # A launch that did not answer every prompt leaves the comparison incomplete, with no spread.
        del drafter["requests"]["cents"]["tokens"]
        partial = probe.compare_runs(run("nospec-8448", [5, 6, 7], 40.0, 30.0), drafter)
        self.assertEqual((partial["verdict"], partial["decode_speed_ratio"]), ("incomplete", None))
        self.assertEqual(probe.compare_runs({"probe": {"name": "nospec-8448"}}, drafter)["prompts"], {})


class Launches(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name)
        self.probes = {item["name"]: item for item in probe.load_plan()}
        self.stopped = []

    def launch(self, name, outcome, text, argv=None, complete=None, metrics=None, plan=None):
        if plan:
            self.probes = {item["name"]: item for item in probe.load_plan(plan)}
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

    def test_the_w56_diagnostic_times_both_launches_and_compares_them(self):
        def feed(per_request, spec):
            texts = []
            for n in range(6):
                text = TIMING % dict(decode=n * per_request, count=n, prefill=n * 0.1, intervals=n * 2, tokens=n * 3)
                if spec:
                    text += METRICS % dict(drafts=n * 10, draft_tokens=n * 70, accepted=n * 20, first=n * 8,
                                           second=n * 6)
                texts.append(text)
            # One reading for the launch, one before and one after each request, one at the end.
            return [texts[0]] + [texts[n + step] for n in range(5) for step in (0, 1)] + [texts[5]]

        def complete(ids, cap):
            return {"token_ids": [1, 2, 200006], "finish_reason": "stop"}

        kv = "100,000 tokens, Maximum concurrency for 8,448 tokens per request: 11.84x"
        plain = self.launch("nospec-8448", "ready", serve_log(kv, kv_bytes=2000000000), complete=complete,
                            metrics=feed(0.5, False), plan=DIAG)
        self.assertEqual(plain["unit_environment"]["KV_BYTES"], "2000000000")
        self.assertNotIn("--speculative-config", plain["expected_argv"])
        self.assertNotIn("comparison", plain)
        self.assertEqual(plain["requests"]["csv"]["timing"]["decode_tokens_per_s"], 4.0)
        self.assertEqual(plain["requests"]["csv"]["prompt_tokens"], 1)
        self.assertGreaterEqual(plain["requests"]["csv"]["wall_seconds"], 0.0)
        self.assertIsNone(plain["acceptance"]["acceptance_rate"])
        drafter = self.launch("dspark-8448", "ready", serve_log(kv, speculative="SpeculativeConfig(method='dspark')",
                                                                kv_bytes=2000000000),
                              complete=complete, metrics=feed(0.25, True), plan=DIAG)
        self.assertIn("--speculative-config", drafter["expected_argv"])
        row = drafter["requests"]["splice"]
        self.assertEqual((row["spec_counters"]["before"]["drafts"], row["spec_counters"]["after"]["drafts"]),
                         (30.0, 40.0))
        self.assertEqual(row["acceptance"]["mean_accepted_per_draft"], 2.0)
        self.assertEqual(drafter["comparison"]["verdict"], "pass")
        self.assertEqual(drafter["comparison"]["decode_speed_ratio"]["median"], 2.0)
        self.assertEqual(self.stopped, ["d-probe", "d-probe"])

    def test_the_w56_exit_restores_and_verifies_without_a_request(self):
        frozen = {item["name"]: item for item in probe.load_plan(DIAG)}["frozen"]
        kv = "277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x"
        state = {"kv_capacity": kv, "process_argv": FROZEN_ARGV, "effective_config_sha256": "f3c7"}
        memory = MagicMock()
        memory.__enter__.return_value.close.return_value = {"peak_mib_per_card": {"0": 15130, "1": 15146}}
        with (patch.object(arm_runtime, "CardMemory", return_value=memory),
              patch.object(arm_runtime, "frozen_manifest", return_value={}),
              patch.object(arm_runtime, "frozen_stack", return_value=state),
              patch.object(arm_runtime, "queue", return_value={"running": 0.0, "waiting": 0.0}),
              patch.object(probe.subprocess, "run", return_value=MagicMock(returncode=3)),
              patch.object(runtime, "restore") as restore,
              patch.object(probe.capacity, "run") as admission):
            record = probe.frozen_probe(self.output, frozen, gate)
        restore.assert_called_once_with()
        admission.assert_not_called()
        self.assertEqual((record["status"], record["restored"], record["startup_kv_line"]), ("complete", True, kv))
        self.assertEqual(record["reading"]["formula"], "exact")
        self.assertEqual(record["queue"], {"running": 0.0, "waiting": 0.0})
        self.assertNotIn("admission", record)


class FitPlan(unittest.TestCase):
    def test_route_a_runs_largest_first_then_route_b_then_the_frozen_launch(self):
        probes = probe.load_plan(FIT)
        self.assertEqual([(item["name"], item["kind"], item.get("route")) for item in probes],
                         [("a-seqs4", "route", "A"), ("a-seqs2", "route", "A"), ("a-seqs1", "route", "A"),
                          ("b", "route", "B"), ("frozen", "frozen", None)])
        for item in probes[:4]:
            self.assertEqual(item["env"], arm_runtime.load_arm(item["arm"])["env"])
            self.assertEqual(arm_runtime.merged(item["env"])["MAX_LEN"], "262144")
            self.assertEqual(item["requests"]["max_tokens"], 1024)
        # At most three route A values, each tried only while no larger one has fitted; B is always probed.
        self.assertEqual([item.get("unless_fit") for item in probes[:4]],
                         [None, ["a-seqs4"], ["a-seqs4", "a-seqs2"], None])
        self.assertEqual((probes[-1]["env"], probes[-1]["admission"]), ({}, False))
        self.assertEqual(probe.PLANS["dspark-fit-window"], "d-fit.")

    def test_route_predictions_come_from_the_launch_values(self):
        predicted = {item["name"]: probe.prediction(item) for item in probe.load_plan(FIT)}
        self.assertEqual({name: (row["pages_needed"], row["pool_pages"], row["kv_tokens"], row["boots"])
                          for name, row in predicted.items() if name != "frozen"},
                         {"a-seqs4": (5075, 5086, 262712, True), "a-seqs2": (5075, 5086, 262712, True),
                          "a-seqs1": (5075, 5086, 262712, True), "b": (4343, 4357, 262989, True)})
        # After the window: the arithmetic now carries what it read, and predicts that none of them boots.
        self.assertEqual([(predicted[name]["memory"]["startup_mib"], predicted[name]["memory"]["boots"])
                          for name in ("a-seqs4", "a-seqs2", "a-seqs1", "b")],
                         [(16231, False), (16122, False), (16068, False), (16108, False)])
        self.assertEqual(predicted["frozen"]["kv_tokens"], 277692)

    def test_a_route_probe_must_name_a_route_launch_and_an_earlier_probe(self):
        plan = json.loads(FIT.read_text())
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "plan.json"
            for change in ({"arm": "dspark"}, {"kind": "boot"}, {"unless_fit": ["b"]}):
                path.write_text(json.dumps({"probes": [plan["probes"][0] | change, *plan["probes"][1:]]}))
                with self.assertRaises(ValueError):
                    probe.load_plan(path)


class RouteCPlan(unittest.TestCase):
    def test_route_c_runs_largest_max_seqs_first_then_the_frozen_launch(self):
        probes = probe.load_plan(ROUTE_C)
        self.assertEqual([(item["name"], item["kind"], item.get("route")) for item in probes],
                         [("c-seqs4", "route", "C"), ("c-seqs2", "route", "C"), ("c-seqs1", "route", "C"),
                          ("frozen", "frozen", None)])
        for item, seqs in zip(probes[:3], ("4", "2", "1")):
            self.assertEqual(item["env"], {"SPEC": "1", "INKLING_CONV_TAIL": "1", "MAX_SEQS": seqs,
                                           "KV_BYTES": "5140000000"})
            self.assertEqual(arm_runtime.merged(item["env"])["MAX_LEN"], "262144")
            self.assertEqual(item["requests"], probe.load_plan(FIT)[0]["requests"])
        # Stop at the first that fits: each smaller value is tried only while no larger one has fitted.
        self.assertEqual([item.get("unless_fit") for item in probes[:3]],
                         [None, ["c-seqs4"], ["c-seqs4", "c-seqs2"]])
        self.assertEqual((probes[-1]["env"], probes[-1]["admission"]), ({}, False))
        self.assertEqual(probe.PLANS["dspark-route-c-window"], "d-fitc.")

    def test_route_c_predictions_are_the_rfc_clarification_figures(self):
        predicted = {item["name"]: probe.prediction(item) for item in probe.load_plan(ROUTE_C)}
        for name in ("c-seqs4", "c-seqs2", "c-seqs1"):
            row = predicted[name]
            self.assertEqual((row["pages_needed"], row["pool_pages"], row["kv_tokens"], row["boots"]),
                             (4343, 4357, 262989, True))
        self.assertEqual([(predicted[name]["memory"]["startup_mib"], predicted[name]["memory"]["peak_mib"],
                           predicted[name]["memory"]["headroom_mib"], predicted[name]["memory"]["fits"])
                          for name in ("c-seqs4", "c-seqs2", "c-seqs1")],
                         [(15452, 15656, 343, True), (15343, 15547, 452, True), (15289, 15493, 506, True)])
        # The plan's prediction text states the same numbers the arithmetic gives.
        for name, text in (("c-seqs4", "15,656 MiB"), ("c-seqs2", "15,547 MiB"), ("c-seqs1", "15,493 MiB")):
            self.assertIn(text, predicted[name]["text"])
            self.assertIn("262,989 tokens", predicted[name]["text"])
        self.assertEqual(predicted["frozen"]["kv_tokens"], 277692)


class RouteCFixPlan(unittest.TestCase):
    def test_the_fixed_launch_takes_the_same_readings_in_the_gate_directory(self):
        probes = probe.load_plan(ROUTE_C_FIX)
        self.assertEqual([(item["name"], item["kind"], item.get("route"), item.get("arm")) for item in probes],
                         [("c-fix-seqs4", "route", "C", FIXED), ("frozen", "frozen", None, None)])
        fixed, old = probes[0], probe.load_plan(ROUTE_C)[0]
        fix = arm_runtime.overlay()
        self.assertEqual(fixed["overlay"], fix)
        self.assertEqual(fixed["env"], old["env"] | {"KV_BYTES": "5250000000", "PYTHONPATH": fix["pythonpath"]})
        self.assertEqual(fixed["requests"], old["requests"])
        self.assertNotIn("unless_fit", fixed)
        # The readings are the first stage of the gate window, so they are saved in the gate's directory.
        self.assertEqual(probe.PLANS["dspark-route-c-fix-window"], f"d-{FIXED}.")

    def test_the_prediction_carries_the_fix_pages_and_the_larger_budget(self):
        row = probe.prediction(probe.load_plan(ROUTE_C_FIX)[0])
        self.assertEqual((row["pages_needed"], row["pool_pages"], row["kv_tokens"], row["boots"]),
                         (4445, 4450, 262438, True))
        self.assertEqual((row["memory"]["startup_mib"], row["memory"]["peak_mib"], row["memory"]["headroom_mib"],
                          row["memory"]["fits"]), (15557, 15761, 238, True))
        for text in ("262,438 tokens", "4,445 of 4,450", "15,761 MiB", "238 MiB"):
            self.assertIn(text, row["text"])


class Routes(unittest.TestCase):
    KV = {"c-fix-seqs4": FIXED_KV,
          "a-seqs4": "262,712 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
          "b": "262,989 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
          "c-seqs4": "262,989 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
          "c-seqs2": "262,989 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x"}

    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name)
        self.probes = {item["name"]: item for item in probe.load_plan(FIT)}
        self.route_c = {item["name"]: item for item in probe.load_plan(ROUTE_C)}
        self.route_fix = {item["name"]: item for item in probe.load_plan(ROUTE_C_FIX) if item["kind"] == "route"}
        self.stopped = []
        self.fix_log = None

    def launch(self, name, peak=(15700, 15716), outcome="ready", admission="pass", environment=None, kv=None,
               alive=True, workers=None):
        item = (self.probes | self.route_c | self.route_fix)[name]
        return self.launch_item(item, peak, outcome, admission, environment, kv, alive, workers)

    def launch_item(self, item, peak, outcome, admission, environment, kv, alive, workers):
        name = item["name"]
        env = arm_runtime.merged(item["env"])
        text = serve_log(kv or self.KV[name], speculative="SpeculativeConfig(method='dspark', num_spec_tokens=7)",
                         kv_bytes=int(env["KV_BYTES"]))
        if item.get("overlay"):
            text += fix_lines(item["overlay"]["sha256"]) if self.fix_log is None else self.fix_log
        if outcome != "ready":
            text = "\n".join(text.splitlines()[:2]) + "\ntorch.AcceleratorError: CUDA error: out of memory\n"
        memory = MagicMock()
        memory.__enter__.return_value.close.return_value = {
            "peak_mib_per_card": {"0": peak[0], "1": peak[1]}, "samples": 9, "source": "nvidia-smi memory.used"}
        models = {"data": [{"id": runtime.MODEL, "root": "/models/nvfp4", "max_model_len": 262144}]}
        steps = [TIMING % dict(decode=n * 0.25, count=n, prefill=n * 0.1, intervals=n * 2, tokens=n * 3)
                 + METRICS % dict(drafts=n * 10, draft_tokens=n * 70, accepted=n * 20, first=n * 8, second=n * 6)
                 for n in range(6)]
        feed = iter([steps[0]] + [steps[n + step] for n in range(5) for step in (0, 1)] + [steps[5]])
        client = MagicMock()
        client.complete.return_value = {"token_ids": [1, 2, 200006], "finish_reason": "stop"}
        passthrough = {key: value for key, value in item["env"].items() if key not in arm_runtime.SCRIPT_KEYS}
        state = ({}, arm_runtime.launch_argv(env), [f"{key}={value}" for key, value in env.items()],
                 passthrough if environment is None else environment)

        def admit(output, name, log):
            self.assertEqual((name, log), (f"{item['name']}-capacity", output / f"{item['name']}.serve.log"))
            if admission == "dies":
                raise OSError("Connection refused")
            passed = admission == "pass"
            gate.write(output / f"{name}.json", {
                "admitted": True, "finish_reason": "length", "prompt_tokens": 262080,
                "preemptions": 0.0 if passed else 1.0, "oom_lines": [], "passed": passed,
                "memory": {"peak_mib_per_card": {"0": peak[0], "1": peak[1]}}, "checks": {"no_preemption": passed}})
            return 0 if passed else 1

        def active(command, **_):
            return MagicMock(returncode=0 if command[-1] == "d-probe" and alive else 3)

        def read_workers(unit, keys):
            self.assertEqual((unit, dict(keys)), ("d-probe", passthrough))
            if workers == "gone":
                raise OSError("No such process")
            if workers is None:
                # As on the live engine: the inherited block zeroed, so the variable is not visible.
                return {pid: worker({key: None for key in passthrough}, zeroed=1232) for pid in ("21", "22")}
            return workers

        manifest = {"coding": {key: {"ids": [index]} for index, key in enumerate(probe.dspark_greedy.SLOTS)}}
        with (patch.object(arm_runtime, "CardMemory", return_value=memory),
              patch.object(arm_runtime, "start", return_value=0) as start,
              patch.object(arm_runtime, "install_overlay", side_effect=lambda declared: self.stopped.append(
                  "install") or declared["files"]) as install,
              patch.object(arm_runtime, "wait_startup", return_value=(outcome, text)),
              patch.object(arm_runtime, "stop", side_effect=self.stopped.append),
              patch.object(arm_runtime, "queue", return_value={"running": 0.0, "waiting": 0.0}),
              patch.object(arm_runtime, "frozen_manifest", return_value=manifest),
              patch.object(arm_runtime, "unit_state", return_value=state),
              patch.object(arm_runtime, "worker_environment", side_effect=read_workers),
              patch.object(arm_runtime, "card_usable", return_value={
                  "0": {"total_mib": 16380, "reserved_mib": 381, "usable_mib": 15999},
                  "1": {"total_mib": 16380, "reserved_mib": 384, "usable_mib": 15996}}),
              patch.object(probe, "observed_argv", return_value=state[1] if outcome == "ready" else None),
              patch.object(probe, "w56_record", side_effect=lambda side: run(
                  side, [1, 2, 200006], 8.0 if side == "dspark-8448" else 4.0, 1.0)),
              patch.object(probe.dspark_greedy, "w48_targets",
                           return_value={key: [1, 2, 200006] for key in probe.dspark_greedy.SLOTS}),
              patch.object(probe.capacity, "run", side_effect=admit),
              patch.object(probe.subprocess, "run", side_effect=active),
              patch.object(gate, "VLLM", return_value=client),
              patch.object(runtime, "get", side_effect=lambda path: json.dumps(models) if path == "/v1/models"
                           else next(feed))):
            record = probe.launch_probe(self.output, item, gate)
            self.assertEqual((start.call_args.args[0], start.call_args.args[2]), ("d-probe", env))
            self.assertEqual(install.call_count, 1 if item.get("overlay") else 0)
        self.assertEqual(self.stopped[-1], "d-probe")
        self.assertEqual(json.loads((self.output / f"{name}.json").read_text())["status"], "complete")
        return record

    def test_a_route_that_passes_every_reading_fits(self):
        record = self.launch("b")
        self.assertTrue(record["fits"])
        self.assertTrue(all(record["checks"].values()))
        self.assertEqual(set(record["checks"]), {"kv_line", "max_model_len", "argv", "drafter_and_bf16_kv",
                                                 "unit_environment", "process_environment",
                                                 "worker_environment", "conv_tail_layout", "admission",
                                                 "short_prompts", "booted", "headroom"})
        self.assertEqual({pid: (row["variables"], row["zeroed_prefix_bytes"])
                          for pid, row in record["worker_environment"].items()},
                         {"21": ({"INKLING_CONV_TAIL": None}, 1232), "22": ({"INKLING_CONV_TAIL": None}, 1232)})
        self.assertEqual(record["conv_tail_layout"], {
            "kv_tokens": 262989, "kv_tokens_with_conv_tail": 262989, "boots_without_conv_tail": False,
            "kv_tokens_without_conv_tail": 225056, "proves_conv_tail": True})
        # Counted from what the card can hold, 15,999 and 15,996 MiB, not from its 16,380 MiB total.
        self.assertEqual(record["headroom_mib"], {"0": 299, "1": 280})
        self.assertEqual(record["card_memory"]["1"], {"total_mib": 16380, "reserved_mib": 384, "usable_mib": 15996})
        self.assertEqual(record["process_environment"], {"INKLING_CONV_TAIL": "1"})
        self.assertEqual(record["unit_environment"]["KV_BYTES"], "5140000000")
        self.assertEqual(record["reading"]["formula"], "exact")
        self.assertEqual((record["reading"]["predicted_peak_mib"], record["reading"]["difference_mib"]),
                         (16312, 15700 - 16312))
        self.assertEqual(record["admission"]["prompt_tokens"], 262080)
        self.assertEqual(tuple(record["requests"]), probe.dspark_greedy.SLOTS)
        # Read against both W56 launches: the DSpark one for acceptance and speed, the plain one for the gain.
        self.assertEqual(record["w56"]["dspark-8448"]["decode_speed_ratio"]["median"], 1.0)
        self.assertEqual(record["w56"]["nospec-8448"]["decode_speed_ratio"]["median"], 2.0)
        self.assertEqual(record["acceptance"]["mean_accepted_per_draft"], 2.0)
        self.assertIn("RFC-0059 route probe", record["label"])

    def fresh(self, **change):
        self.temporary.cleanup()
        self.temporary = tempfile.TemporaryDirectory()
        self.output = Path(self.temporary.name)
        self.fix_log = change.get("fix_log")

    def test_the_fixed_launch_fits_only_with_the_fix_proven_in_its_log_and_kv_line(self):
        fix = arm_runtime.overlay()
        record = self.launch("c-fix-seqs4", workers={pid: worker({"INKLING_CONV_TAIL": "1",
                                                                  "PYTHONPATH": fix["pythonpath"]})
                                                     for pid in ("21", "22")})
        self.assertTrue(record["fits"])
        self.assertTrue(record["checks"]["conv_tail_fix"] and record["checks"]["conv_tail_layout"])
        # Installed before the launch, then read back from this launch's own log.
        self.assertEqual(self.stopped[0], "install")
        self.assertEqual((record["overlay_installed"], record["conv_tail_fix"]["sha256"],
                          record["conv_tail_fix"]["installed_files"], record["conv_tail_fix"]["pythonpath"]),
                         (fix["files"], fix["sha256"], fix["files"], fix["pythonpath"]))
        self.assertEqual(record["conv_tail_layout"]["kv_tokens_without_the_fix"], 268602)
        self.assertEqual(record["process_environment"], {"INKLING_CONV_TAIL": "1",
                                                         "PYTHONPATH": fix["pythonpath"]})
        self.assertEqual(record["unit_environment"]["KV_BYTES"], "5250000000")
        self.assertEqual((record["reading"]["formula"], record["reading"]["predicted_peak_mib"]), ("exact", 15761))
        self.assertEqual(probe.summary(record)["conv_tail_fix"]["proves_fix_loaded"], True)
        for label, text in (("no fix line", ""), ("another digest", fix_lines("0" * 64))):
            with self.subTest(case=label):
                self.fresh(fix_log=text)
                record = self.launch("c-fix-seqs4")
                self.assertEqual((record["fits"], record["checks"]["conv_tail_fix"]), (False, False))
        # Patch 6's unfixed layout at the same budget is another KV line: the launch is not the declared one.
        self.fresh()
        record = self.launch("c-fix-seqs4",
                             kv="268,602 tokens, Maximum concurrency for 262,144 tokens per request: 1.02x")
        self.assertEqual((record["fits"], record["checks"]["conv_tail_layout"], record["checks"]["conv_tail_fix"]),
                         (False, False, False))

    def test_headroom_under_150_mib_on_either_card_does_not_fit(self):
        record = self.launch("a-seqs4", peak=(15819, 15847))
        self.assertEqual(record["headroom_mib"], {"0": 180, "1": 149})
        self.assertEqual((record["checks"]["headroom"], record["checks"]["admission"], record["fits"]),
                         (False, True, False))
        self.assertEqual(record["reading"]["peak_mib"], 15819)
        exact = self.launch("b", peak=(15830, 15846))
        self.assertEqual((exact["headroom_mib"]["1"], exact["fits"]), (150, True))
        # A peak that leaves 300 MiB below memory.total is not headroom: 81 MiB of it is the driver's.
        self.temporary.cleanup()
        self.temporary = tempfile.TemporaryDirectory()
        self.output = Path(self.temporary.name)
        reserved = self.launch("b", peak=(16080, 16080))
        self.assertEqual((reserved["headroom_mib"], reserved["fits"]), ({"0": -81, "1": -84}, False))

    def test_a_launch_that_does_not_boot_does_not_fit_and_sends_nothing(self):
        record = self.launch("a-seqs4", outcome="failed", peak=(15986, 15994))
        self.assertEqual((record["booted"], record["fits"]), (False, False))
        self.assertEqual(record["checks"], {"booted": False, "headroom": False})
        self.assertEqual(record["headroom_mib"], {"0": 13, "1": 2})
        self.assertIn("out of memory", record["refusal"][0])
        self.assertNotIn("admission", record)
        self.assertNotIn("requests", record)

    def test_a_failed_or_fatal_admission_request_does_not_fit(self):
        preempted = self.launch("a-seqs4", admission="preempted")
        self.assertEqual((preempted["checks"]["admission"], preempted["fits"]), (False, False))
        self.assertEqual(tuple(preempted["requests"]), probe.dspark_greedy.SLOTS)
        died = self.launch("b", admission="dies", alive=False)
        self.assertEqual((died["checks"]["admission"], died["checks"]["short_prompts"], died["fits"]),
                         (False, False, False))
        self.assertIn("Connection refused", died["admission_error"])
        self.assertNotIn("requests", died)

    def test_the_declared_environment_and_capacity_are_checked(self):
        missing = self.launch("b", environment={})
        self.assertEqual((missing["checks"]["process_environment"], missing["fits"]), (False, False))
        self.temporary.cleanup()
        self.temporary = tempfile.TemporaryDirectory()
        self.output = Path(self.temporary.name)
        short = self.launch("b", kv="262,100 tokens, Maximum concurrency for 262,144 tokens per request: 0.99x")
        self.assertEqual((short["checks"]["kv_line"], short["fits"]), (False, False))

    def test_route_c_fits_only_with_conv_tail_read_in_every_live_worker(self):
        record = self.launch("c-seqs4", peak=(15656, 15672))
        self.assertTrue(record["fits"])
        self.assertEqual(record["probe"]["route"], "C")
        self.assertEqual(record["unit_environment"] | {"EXTRA": ""}, {
            "MAX_LEN": "262144", "MAX_SEQS": "4", "KV_BYTES": "5140000000", "EXTRA": "", "SPEC": "1",
            "INKLING_CONV_TAIL": "1"})
        self.assertEqual(record["headroom_mib"], {"0": 343, "1": 324})
        self.assertEqual((record["reading"]["predicted_peak_mib"], record["reading"]["difference_mib"]), (15656, 0))
        self.assertEqual(record["reading"]["formula"], "exact")
        self.assertEqual((record["checks"]["worker_environment"], record["checks"]["conv_tail_layout"]),
                         (True, True))
        cases = {"a readable worker without it": {"21": worker({"INKLING_CONV_TAIL": "1"}),
                                                  "22": worker({"INKLING_CONV_TAIL": None})},
                 "a worker with another value": {"21": worker({"INKLING_CONV_TAIL": "0"}, zeroed=1232)},
                 "no worker seen": {}, "workers gone": "gone"}
        for label, workers in cases.items():
            with self.subTest(case=label):
                self.temporary.cleanup()
                self.temporary = tempfile.TemporaryDirectory()
                self.output = Path(self.temporary.name)
                record = self.launch("c-seqs2", workers=workers)
                self.assertEqual((record["checks"]["worker_environment"], record["checks"]["process_environment"],
                                  record["checks"]["conv_tail_layout"], record["fits"]), (False, True, True, False))
                self.assertEqual("worker_environment_error" in record, workers == "gone")
        # A KV line that is not the conv-tail layout does not fit, whatever the environment says.
        self.temporary.cleanup()
        self.temporary = tempfile.TemporaryDirectory()
        self.output = Path(self.temporary.name)
        other = self.launch("c-seqs2", kv="262,712 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x")
        self.assertEqual((other["checks"]["conv_tail_layout"], other["checks"]["kv_line"], other["fits"]),
                         (False, True, False))

    def test_route_c_choice_is_the_largest_max_seqs_that_fits_or_nothing(self):
        probes = list(self.route_c.values())
        cases = (
            ({"c-seqs4": True, "c-seqs2": None, "c-seqs1": None}, ("C", "dspark-fit-c-seqs4")),
            ({"c-seqs4": False, "c-seqs2": True, "c-seqs1": None}, ("C", "dspark-fit-c-seqs2")),
            ({"c-seqs4": False, "c-seqs2": False, "c-seqs1": True}, ("C", "dspark-fit-c-seqs1")),
            ({"c-seqs4": False, "c-seqs2": False, "c-seqs1": False}, (None, None)),
        )
        for fits, expected in cases:
            with self.subTest(fits=fits), tempfile.TemporaryDirectory() as temporary:
                self.output = Path(temporary)
                for name, value in fits.items():
                    gate.write(self.output / f"{name}.json", {
                        "probe": self.route_c[name], "status": "skipped" if value is None else "complete",
                        "fits": value})
                choice = probe.choose(self.output, probes, gate)
                self.assertEqual((choice["route"], choice["arm"], choice["complete"]), (*expected, True))
                self.assertEqual(choice["rule"], probe.ROUTE_C_RULE)
                self.assertEqual(len(choice["probes"]), 3)
        with tempfile.TemporaryDirectory() as temporary:
            self.output = Path(temporary)
            gate.write(self.output / "c-seqs4.json", {"probe": self.route_c["c-seqs4"], "status": "complete",
                                                      "fits": False})
            skipped = probe.skip_probe(self.output, self.route_c["c-seqs2"], gate)
            self.assertIsNone(skipped)
            gate.write(self.output / "c-seqs2.json", {"probe": self.route_c["c-seqs2"], "status": "complete",
                                                      "fits": True})
            skipped = probe.skip_probe(self.output, self.route_c["c-seqs1"], gate)
            self.assertEqual((skipped["status"], skipped["skipped_because"]), ("skipped", "c-seqs2 fits"))

    def record(self, name, **fields):
        gate.write(self.output / f"{name}.json", {"probe": self.probes[name]} | fields)

    def test_a_smaller_max_seqs_is_skipped_once_a_larger_one_fits(self):
        self.record("a-seqs4", status="complete", fits=False)
        self.assertIsNone(probe.skip_probe(self.output, self.probes["a-seqs2"], gate))
        self.record("a-seqs2", status="complete", fits=True)
        skipped = probe.skip_probe(self.output, self.probes["a-seqs1"], gate)
        self.assertEqual((skipped["status"], skipped["fits"], skipped["skipped_because"]),
                         ("skipped", None, "a-seqs2 fits"))
        self.assertEqual(json.loads((self.output / "a-seqs1.json").read_text())["status"], "skipped")
        self.assertIsNone(probe.skip_probe(self.output, self.probes["b"], gate))

    def test_choice_is_route_a_if_it_fits_else_route_b(self):
        probes = list(self.probes.values())
        cases = (
            ({"a-seqs4": True, "a-seqs2": None, "a-seqs1": None, "b": True}, ("A", "dspark-fit-a-seqs4")),
            ({"a-seqs4": False, "a-seqs2": True, "a-seqs1": None, "b": True}, ("A", "dspark-fit-a-seqs2")),
            ({"a-seqs4": False, "a-seqs2": False, "a-seqs1": True, "b": False}, ("A", "dspark-fit-a-seqs1")),
            ({"a-seqs4": False, "a-seqs2": False, "a-seqs1": False, "b": True}, ("B", "dspark-fit-b")),
            ({"a-seqs4": False, "a-seqs2": False, "a-seqs1": False, "b": False}, (None, None)),
        )
        for fits, expected in cases:
            with self.subTest(fits=fits), tempfile.TemporaryDirectory() as temporary:
                self.output = Path(temporary)
                for name, value in fits.items():
                    self.record(name, status="skipped" if value is None else "complete", fits=value)
                choice = probe.choose(self.output, probes, gate)
                self.assertEqual((choice["route"], choice["arm"], choice["complete"]), (*expected, True))
                self.assertEqual(choice["rule"], probe.CHOICE_RULE)
        # A window that stopped before every route was read chooses nothing.
        with tempfile.TemporaryDirectory() as temporary:
            self.output = Path(temporary)
            self.record("a-seqs4", status="complete", fits=True)
            choice = probe.choose(self.output, probes, gate)
            self.assertEqual((choice["route"], choice["complete"]), (None, False))


if __name__ == "__main__":
    unittest.main()
