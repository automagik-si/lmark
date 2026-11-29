// Package keys computes the comparability keys of a run record (RFC-0001 section 4, RFC-0002 section 5) and the
// task version (RFC-0004 section 9). Every key is "sha256:" plus the sha256 of the RFC 8785 canonical JSON of a
// fixed selection of record fields.
package keys

import (
	"fmt"

	"automagik.si/lmark/internal/jcs"
)

// HarnessRunSpecific are harness fields left out of system_key: the argv (jail paths and the prompt placeholder)
// and the per-file hashes of the profile after warm-up (omp's databases hold ids and timestamps).
var HarnessRunSpecific = []string{"argv", "profile_files"}

// ServingOutputIdentical are the serving fields shown not to change the output (RFC-0002 section 4). Every other
// serving field counts as output-changing until RFC-0009 shows otherwise.
var ServingOutputIdentical = []string{"max_num_batched_tokens", "async_scheduling", "cuda_graphs", "prefix_caching",
	"relay"}

// ProtocolVersion names the run protocol of RFC-0003 as implemented by this runner: flags, delivery paths, the t0 and
// t_end definitions, the watchdog rule and the subagent policy. Bump it when any of these changes; it is part of
// time_key, so a bump starts a new speed series.
const ProtocolVersion = "rfc0003/1"

// TaskVersion is RFC-0004 section 9: sha256 over JCS of {prompt_sha256, starter_tree_sha256, environment}.
func TaskVersion(manifest map[string]any) (string, error) {
	sel := map[string]any{}
	for _, k := range []string{"prompt_sha256", "starter_tree_sha256", "environment"} {
		v, ok := manifest[k]
		if !ok {
			return "", fmt.Errorf("task manifest has no %s", k)
		}
		sel[k] = v
	}
	return jcs.SHA256Key(sel)
}

func without(m map[string]any, drop []string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		skip := false
		for _, d := range drop {
			if k == d {
				skip = true
			}
		}
		if !skip {
			out[k] = v
		}
	}
	return out
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

// SystemKeyInput is the selection system_key hashes: the model, the harness block without run-specific fields and
// the output-changing serving fields.
func SystemKeyInput(model any, harness, serving map[string]any) map[string]any {
	return map[string]any{
		"model":   model,
		"harness": without(harness, HarnessRunSpecific),
		"serving": without(serving, ServingOutputIdentical),
	}
}

// ConfigKeyInput is the full harness and serving blocks, minus profile_files (its database hashes differ on every
// run, so two runs of one configuration would never share a config_key otherwise).
func ConfigKeyInput(harness, serving map[string]any) map[string]any {
	return map[string]any{"harness": without(harness, []string{"profile_files"}), "serving": serving}
}

// TimeKeyInput is RFC-0001 section 4 and RFC-0002 section 5: task version, config key, host hardware, isolation
// mode, toolchain or image digest, sandbox limits, plus the run protocol.
func TimeKeyInput(taskVersion, configKey string, hosts, environment, protocol map[string]any) map[string]any {
	return map[string]any{
		"task_version":     taskVersion,
		"config_key":       configKey,
		"hosts":            hosts,
		"isolation":        environment["isolation"],
		"toolchain_digest": environment["toolchain_digest"],
		"image_digest":     environment["image_digest"],
		"limits":           environment["limits"],
		"protocol":         protocol,
	}
}

// Protocol is the protocol part of time_key, read from a record.
func Protocol(record map[string]any) map[string]any {
	prompt := asMap(record["prompt"])
	watchdog := asMap(asMap(record["times"])["watchdog"])
	protocol := map[string]any{
		"version":        ProtocolVersion,
		"delivery":       prompt["delivery"],
		"stall_window_s": watchdog["stall_window_s"],
	}
	labels := asMap(asMap(record["run"])["labels"])
	if labels["integrity_audit"] == "strace/1" {
		protocol["integrity_audit"] = labels["integrity_audit"]
	}
	if policy, ok := labels["record_capture"].(string); ok && policy != "" {
		protocol["record_capture"] = policy
	}
	if policy := labels["supply_chain"]; policy == "agent-loopback/1" {
		protocol["supply_chain"] = policy
	}
	return protocol
}

// Keys holds the three comparability keys of a record.
type Keys struct {
	System, Config, Time string
}

// Compute returns the keys of a record in its generic JSON form (see jcs.Normalize).
func Compute(record map[string]any) (Keys, error) {
	run := asMap(record["run"])
	harness := asMap(record["harness"])
	serving := asMap(record["serving"])
	versions := asMap(record["versions"])
	tv, _ := versions["task_version"].(string)
	if tv == "" {
		return Keys{}, fmt.Errorf("record has no versions.task_version")
	}
	var k Keys
	var err error
	if k.System, err = jcs.SHA256Key(SystemKeyInput(run["model"], harness, serving)); err != nil {
		return k, err
	}
	if k.Config, err = jcs.SHA256Key(ConfigKeyInput(harness, serving)); err != nil {
		return k, err
	}
	k.Time, err = jcs.SHA256Key(TimeKeyInput(tv, k.Config, asMap(record["hosts"]), asMap(record["environment"]),
		Protocol(record)))
	return k, err
}
