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
