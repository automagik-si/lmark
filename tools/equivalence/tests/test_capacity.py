import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import MagicMock, patch

import arm_runtime
import capacity
import gate
import runtime


class PageArithmetic(unittest.TestCase):
    def test_formula_reproduces_the_three_measured_startups(self):
        # RFC-0058 "KV capacity arithmetic": two 4.7e9 startups and the frozen 5.6e9 launch.
        for length, chunk, asynchronous, kv_bytes, need, tokens in (
            (8448, 1024, False, 4700000000, 1077, 35156),
            (8448, 1024, True, 4700000000, 1925, 19669),
            (262144, 1024, False, 5600000000, 5041, 277692),
        ):
            with self.subTest(length=length, asynchronous=asynchronous):
                predicted = capacity.predict(length, chunk, asynchronous, kv_bytes)
                self.assertEqual((predicted["pages_needed"], predicted["kv_tokens"]), (need, tokens))
                self.assertTrue(predicted["boots"])
        self.assertEqual(capacity.predict(262144)["free_pages"], 299)
        self.assertEqual(f"{capacity.predict(262144)['concurrency']:.2f}", "1.06")

    def test_d_plan_predictions(self):
        asynchronous = capacity.predict(262144, 1024, True)
        self.assertEqual((asynchronous["pages_needed"], asynchronous["boots"]), (5889, False))
        self.assertEqual(f"{asynchronous['concurrency']:.2f}", "0.91")
        self.assertEqual(capacity.predict(262144, 2048)["pages_needed"], 5889)
        chunk = capacity.predict(262144, 1280)
        self.assertEqual((chunk["pages_needed"], chunk["boots"], chunk["kv_tokens"]), (5253, True, 266485))
        self.assertEqual(capacity.predict(262144, 1344)["free_pages"], 34)
        self.assertEqual(capacity.largest_chunk(262144), 1344)
        self.assertEqual(capacity.in_flight(1024, True), 2048)

    def test_drafter_pages_are_nine_eighths_and_reproduce_every_dspark_reading(self):
        # W56 at 8,448 with 2e9, W55 at 8,448 with 5.6e9, and W55's refusal at 262,144 (5.58 GiB needed).
        self.assertEqual(capacity.page_bytes(), 1048576)
        self.assertEqual(capacity.page_bytes(True), 1179648)
        for kv_bytes, tokens in ((2000000000, 12888), (5600000000, 36096)):
            predicted = capacity.predict(8448, kv_bytes=kv_bytes, dspark=True)
            self.assertEqual((predicted["pages_needed"], predicted["kv_tokens"]), (1111, tokens))
        self.assertEqual(capacity.predict(8448, kv_bytes=2000000000)["kv_tokens"], 14958)
        refused = capacity.predict(262144, dspark=True)
        self.assertEqual((refused["pages_needed"], refused["pool_pages"], refused["boots"]), (5075, 4747, False))
        self.assertEqual(f"{refused['bytes_needed'] / 2 ** 30:.2f}", "5.58")
        for kv_bytes, pool in capacity.POOL_PAGES.items():
            self.assertEqual(capacity.predict(262144, kv_bytes=kv_bytes)["pool_pages"], pool)

    def test_conv_tail_keeps_four_pages_a_group_without_the_drafter_and_eight_with_it(self):
        # 2026-11-28: 140,536 tokens at 8,448 and 5.6e9 with conv-tail on, 321 pages instead of 1,077.
        tail = capacity.predict(8448, conv_tail=True)
        self.assertEqual((tail["pages_needed"], tail["kv_tokens"]), (321, 140536))
        self.assertEqual(capacity.tail_pages(8, 8, 0, 0), 4)
        self.assertEqual(capacity.tail_pages(8, 8, 7, 7), 8)
        self.assertEqual(capacity.pages(262144, 1024, True, False) - capacity.pages(262144, 1024, True, True),
                         6 * (130 - 8))
        # The drafter's own group is one 1,024-token window with 7 lookahead slots.
        self.assertEqual(capacity.pages(262144, 1024, True) - capacity.pages(262144, 1024), 34)

    def test_the_conv_tail_fix_keeps_seventeen_more_pages_a_group_and_needs_a_larger_budget(self):
        # One block per 64-token boundary across the 131-block window a 1,024-token chunk spans.
        self.assertEqual((capacity.BOUNDARY_TOKENS, capacity.CONV_BLOCK), (64, 8))
        self.assertEqual(capacity.boundary_pages(131), 17)
        fixed = capacity.pages(262144, 1024, True, True, True)
        self.assertEqual((capacity.pages(262144, 1024, True, False), capacity.pages(262144, 1024, True, True), fixed),
                         (5075, 4343, 4445))
        self.assertEqual(fixed - 4343, 6 * 17)
        # Without the drafter: 4 tail blocks, 21 with the fix.
        self.assertEqual((capacity.pages(262144, 1024, False, False), capacity.pages(262144, 1024, False, True),
                          capacity.pages(262144, 1024, False, True, True)), (5041, 4285, 4387))
        # Never more than the plain window itself.
        self.assertEqual(capacity.pages(8448, 1024, True, True, True), capacity.pages(8448, 1024, True, True) + 6 * 17)
        with self.assertRaises(ValueError):
            capacity.pages(262144, 1024, True, False, True)
        # Route C's 5.14e9 no longer holds one request; the least that does is 4,445 pages of 9/8 MiB.
        old = capacity.predict(262144, kv_bytes=5140000000, dspark=True, conv_tail=True, conv_tail_fix=True)
        self.assertEqual((old["pages_needed"], old["pool_pages"], old["boots"]), (4445, 4357, False))
        self.assertEqual(old["bytes_needed"], 4445 * 1179648)
        self.assertFalse(capacity.predict(262144, kv_bytes=4445 * 1179648 - 1, dspark=True, conv_tail=True,
                                          conv_tail_fix=True)["boots"])
        new = capacity.predict(262144, kv_bytes=5250000000, dspark=True, conv_tail=True, conv_tail_fix=True)
        self.assertEqual((new["pages_needed"], new["pool_pages"], new["free_pages"], new["kv_tokens"],
                          new["boots"], f"{new['concurrency']:.2f}"), (4445, 4450, 5, 262438, True, "1.00"))
        # The larger pool costs 105 MiB per card against W58's route C: 238 MiB predicted to stay free,
        # over the 150 MiB bar. W58 measured 54 MiB more than its own prediction of 343.
        memory = capacity.predict_memory(5250000000, 4, conv_tail=True)
        self.assertEqual((memory["startup_mib"], memory["peak_mib"], memory["headroom_mib"], memory["fits"]),
                         (15557, 15761, 238, True))
        self.assertEqual(capacity.predict_memory(5140000000, 4, conv_tail=True)["headroom_mib"] - 238, 105)
        self.assertGreaterEqual(memory["headroom_mib"], capacity.HEADROOM_MIB)

    def test_route_launch_values_fit_one_full_request(self):
        route_a = capacity.predict(262144, kv_bytes=6000000000, dspark=True)
        self.assertEqual((route_a["pages_needed"], route_a["pool_pages"], route_a["free_pages"],
                          route_a["kv_tokens"]), (5075, 5086, 11, 262712))
        route_b = capacity.predict(262144, kv_bytes=5140000000, dspark=True, conv_tail=True)
        self.assertEqual((route_b["pages_needed"], route_b["pool_pages"], route_b["free_pages"],
                          route_b["kv_tokens"]), (4343, 4357, 14, 262989))
        for predicted in (route_a, route_b):
            self.assertTrue(predicted["boots"])
            self.assertEqual(f"{predicted['concurrency']:.2f}", "1.00")
        # One page less than the need is refused on either route.
        self.assertFalse(capacity.predict(262144, kv_bytes=5074 * 1179648, dspark=True)["boots"])
        self.assertFalse(capacity.predict(262144, kv_bytes=4342 * 1179648, dspark=True, conv_tail=True)["boots"])

    def test_graph_counts_follow_the_engine_log(self):
        # W56 engine log at MAX_SEQS 16: 35 piecewise, 16 full and 16 drafter graphs.
        self.assertEqual(capacity.dspark_graphs(16), {"piecewise": 35, "full": 16, "drafter": 16, "count": 67,
                                                      "tokens": 5455})
        self.assertEqual([capacity.dspark_graphs(n)["count"] for n in (4, 2, 1)], [19, 11, 7])
        self.assertEqual([capacity.dspark_graphs(n)["piecewise"] for n in (4, 2, 1)], [11, 7, 5])

    def test_memory_arithmetic_agrees_with_the_w57_probe_window(self):
        # W56's own arithmetic at the frozen KV budget, before the 262,144 load cost: about 16,425 MiB.
        self.assertEqual(capacity.predict_memory(5600000000)["startup_mib"] - capacity.LOAD_MIB[False], 16423)
        self.assertEqual(capacity.predict_memory(6000000000)["usable_mib"], 15999)
        # Graph memory runs through the two launches that finished capturing.
        self.assertEqual([capacity.predict_memory(6000000000, n)["graph_mib"] for n in (16, 4, 2, 1)],
                         [1003, 348, 239, 184])
        # No route launch booted: each needs more at startup than the 15,999 MiB the card can hold.
        route_a = {n: capacity.predict_memory(6000000000, n) for n in (4, 2, 1)}
        self.assertEqual({n: row["startup_mib"] for n, row in route_a.items()}, {4: 16231, 2: 16122, 1: 16068})
        route_b = capacity.predict_memory(5140000000, conv_tail=True)
        self.assertEqual((route_b["startup_mib"], route_b["headroom_mib"]), (16108, -313))
        for row in (*route_a.values(), route_b):
            self.assertFalse(row["boots"] or row["fits"])
        # Route C, both routes' changes together: conv-tail's smaller pool and route A's fewer graphs.
        both = {n: capacity.predict_memory(5140000000, n, conv_tail=True) for n in (8, 4, 2, 1)}
        self.assertEqual({n: (row["peak_mib"], row["headroom_mib"], row["fits"]) for n, row in both.items()},
                         {8: (15875, 124, False), 4: (15656, 343, True), 2: (15547, 452, True),
                          1: (15493, 506, True)})

    def test_counter_sums_label_sets_and_reports_absence(self):
        text = ('# HELP vllm:num_preemptions_total x\nvllm:num_preemptions_total{engine="0"} 2.0\n'
                'vllm:num_preemptions_total{engine="1"} 1.0\nvllm:num_preemptions_created{engine="0"} 1.7e+09\n')
        self.assertEqual(capacity.counter(text, "vllm:num_preemptions"), 3.0)
        self.assertIsNone(capacity.counter(text, "vllm:spec_decode_num_drafts"))

    def test_request_size_fits_the_model_length(self):
        self.assertLessEqual(capacity.PROMPT_TOKENS + capacity.OUTPUT_TOKENS, arm_runtime.MAX_LEN)
        pin = json.loads(capacity.PIN.read_text())
        self.assertEqual((pin["count"], pin["scenario"]), (capacity.PROMPT_TOKENS, capacity.SCENARIO))
        self.assertEqual(len(pin["ids_sha256"]), 64)


class AdmissionRequest(unittest.TestCase):
    def run_request(self, complete, metrics_after='vllm:num_preemptions_total{engine="0"} 0.0\n', log_text=""):
        ids = list(range(capacity.PROMPT_TOKENS))
        record = {"ids": ids, "count": len(ids), "ids_sha256": "i", "utf8_sha256": "u", "scenario": "early"}
        with tempfile.TemporaryDirectory() as temporary:
            output = Path(temporary)
            log = output / "serve-agent.log"
            log.write_text("earlier out of memory line\n")
            client = MagicMock()

            def request(prompt, limit):
                with log.open("a") as file:
                    file.write(log_text)
                return complete(prompt, limit)

            client.complete.side_effect = request
            memory = MagicMock()
            memory.__enter__.return_value.close.return_value = {"peak_mib_per_card": {"0": 15700, "1": 15690}}
            metrics = iter(('vllm:num_preemptions_total{engine="0"} 0.0\n', metrics_after))
            with (patch.object(capacity, "pinned_prompt", return_value=record),
                  patch.object(gate, "VLLM", return_value=client) as vllm,
                  patch.object(runtime, "get", side_effect=lambda _: next(metrics)),
                  patch.object(runtime, "LOG", log),
                  patch.object(arm_runtime, "CardMemory", return_value=memory),
                  patch.object(arm_runtime, "queue", return_value={"running": 0.0, "waiting": 0.0})):
                code = capacity.run(output)
                saved = json.loads((output / "capacity.json").read_text())
                salt, = vllm.call_args.args
                self.assertLessEqual(len(salt), 128)
                self.assertFalse(set("@/\\\0").intersection(salt))
                client.complete.assert_called_once_with(ids, capacity.OUTPUT_TOKENS)
                with self.assertRaises(FileExistsError):
                    capacity.run(output)
            return code, saved

    def test_admitted_request_passes_all_four_checks(self):
        code, saved = self.run_request(lambda ids, limit: {
            "finish_reason": "length", "token_ids": [1] * limit, "prompt_token_ids": ids, "text": "x"})
        self.assertEqual(code, 0)
        self.assertTrue(saved["passed"])
        self.assertEqual(saved["prompt_tokens"], 262080)
        self.assertEqual(saved["memory"]["peak_mib_per_card"], {"0": 15700, "1": 15690})
        self.assertEqual(saved["oom_lines"], [])

    def test_a_route_probe_names_its_record_and_reads_its_own_serve_log(self):
        ids = list(range(capacity.PROMPT_TOKENS))
        record = {"ids": ids, "count": len(ids), "ids_sha256": "i", "utf8_sha256": "u", "scenario": "early"}
        with tempfile.TemporaryDirectory() as temporary:
            output = Path(temporary)
            log = output / "b.serve.log"
            log.write_text("startup\n")
            client = MagicMock()

            def request(prompt, limit):
                with log.open("a") as file:
                    file.write("torch.AcceleratorError: CUDA error: out of memory\n")
                return {"finish_reason": "length", "token_ids": [1] * limit, "prompt_token_ids": prompt}

            client.complete.side_effect = request
            memory = MagicMock()
            memory.__enter__.return_value.close.return_value = {"peak_mib_per_card": {"0": 16100, "1": 16116}}
            with (patch.object(capacity, "pinned_prompt", return_value=record),
                  patch.object(gate, "VLLM", return_value=client),
                  patch.object(runtime, "get", return_value='vllm:num_preemptions_total{engine="0"} 0.0\n'),
                  patch.object(runtime, "LOG", output / "absent.log"),
                  patch.object(arm_runtime, "CardMemory", return_value=memory),
                  patch.object(arm_runtime, "queue", return_value={"running": 0.0, "waiting": 0.0})):
                code = capacity.run(output, name="b-capacity", log=log)
            saved = json.loads((output / "b-capacity.json").read_text())
            self.assertEqual((code, saved["checks"]["no_oom_line"], len(saved["oom_lines"])), (1, False, 1))
            self.assertFalse((output / "capacity.json").exists())

    def test_refusal_preemption_and_oom_each_fail_the_proof(self):
        def refuse(ids, limit):
            raise ValueError("vLLM returned 400: maximum context length is 262144 tokens")

        code, saved = self.run_request(refuse)
        self.assertEqual((code, saved["admitted"], saved["passed"]), (1, False, False))
        self.assertIn("maximum context length", saved["error"])
        fine = lambda ids, limit: {"finish_reason": "stop", "token_ids": [1], "prompt_token_ids": ids}  # noqa: E731
        code, saved = self.run_request(fine, 'vllm:num_preemptions_total{engine="0"} 1.0\n')
        self.assertEqual((code, saved["checks"]["no_preemption"]), (1, False))
        code, saved = self.run_request(fine, log_text="torch.OutOfMemoryError: CUDA out of memory\n")
        self.assertEqual((code, saved["checks"]["no_oom_line"], len(saved["oom_lines"])), (1, False, 1))


if __name__ == "__main__":
    unittest.main()
