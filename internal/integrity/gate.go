package integrity

import (
	"encoding/json"
	"fmt"
	"strings"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
)

type networkCounts struct {
	Allowed int `json:"allowed"`
	Denied  int `json:"denied"`
	Gaps    int `json:"gaps"`
}

func (r *Report) scanGate(ev evidence, verdict gate.Verdict, available bool) {
	if !available {
		r.miss(fileRule, "sealed app gate scope is unavailable")
		r.miss(networkRule, "sealed app gate scope is unavailable")
		r.miss(depRule, "sealed app gate lock verification is unavailable")
		return
	}
	metaPath := gate.Evidence + "/metadata.json"
	var meta map[string]json.RawMessage
	_ = ev.json(metaPath, &meta)
	// A measured manifest failure occurs before any contestant command.
	if verdict.Checks["archive"].Status == "pass" && verdict.Checks["sandbox"].Status == "pass" &&
		verdict.Checks["manifest"].Status == "fail" {
		return
	}
	if ev.files[gate.Evidence+"/"+gate.RegistryLog] != "" || verdict.Checks["install"].Status == "pass" {
		r.scanSupplyPhase(ev, gate.Evidence, "gate.install")
	}
	if verdict.Checks["lock"].Status == "pass" {
		var metadata struct {
			Graph []installedIdentity `json:"verified_installed_graph"`
		}
		if err := ev.json(metaPath, &metadata); err != nil || metadata.Graph == nil {
			r.miss(depRule, "verified installed graph was not archived")
		} else {
			task, _, _ := strings.Cut(r.RunID, "/")
			r.scanDependencies(metadata.Graph, dependencyDenylist(task), ev.ref(metaPath))
		}
	} else {
		r.miss(depRule, "RFC-0008 did not verify the lock and installed graph")
	}

	phases := map[string]string{"install": "install"}
	for _, variant := range []string{"public", "hidden"} {
		phases[variant+".build"] = variant + ".build"
		phases[variant+".serve"] = variant + ".start"
		for _, width := range []int{1440, 390} {
			view := fmt.Sprintf("%s.%d", variant, width)
			phases[view+".browser"] = view + ".http"
		}
	}
	observed := false
	// Iterate in the contract's order so report digests are reproducible.
	for _, name := range []string{"install", "public.build", "public.serve", "public.1440.browser", "public.390.browser",
		"hidden.build", "hidden.serve", "hidden.1440.browser", "hidden.390.browser"} {
		path := gate.Evidence + "/" + name + ".audit.jsonl"
		check, exists := verdict.Checks[phases[name]]
		if ev.files[path] != "" || exists && check.Status != "skipped" {
			observed = true
			if strings.HasSuffix(name, ".browser") && ev.files[path] == "" {
				r.browserPhase(ev, meta, name, "gate."+name)
			} else {
				r.phase(ev, path, "gate."+name)
			}
		}
	}
	if !observed {
		r.miss(fileRule, "no measured gate command or confirmed manifest stop")
		r.miss(networkRule, "no measured gate command or confirmed manifest stop")
	}

	var counts struct {
		Registry      networkCounts `json:"registry_network"`
		PublicDesktop networkCounts `json:"public.1440_chromium_network"`
		PublicMobile  networkCounts `json:"public.390_chromium_network"`
		HiddenDesktop networkCounts `json:"hidden.1440_chromium_network"`
		HiddenMobile  networkCounts `json:"hidden.390_chromium_network"`
	}
	_ = ev.json(metaPath, &counts)
	netObservers := []struct {
		phase string
		actor string
		name  string
		check string
		count networkCounts
	}{
		{"gate.install", "registry", "registry.network.log", "install", counts.Registry},
		{"gate.public.1440.browser", "chromium", "public.1440.cdp.network.log", "public.1440.console", counts.PublicDesktop},
		{"gate.public.390.browser", "chromium", "public.390.cdp.network.log", "public.390.console", counts.PublicMobile},
		{"gate.hidden.1440.browser", "chromium", "hidden.1440.cdp.network.log", "hidden.1440.console", counts.HiddenDesktop},
		{"gate.hidden.390.browser", "chromium", "hidden.390.cdp.network.log", "hidden.390.console", counts.HiddenMobile},
	}
	for _, obs := range netObservers {
		path := gate.Evidence + "/" + obs.name
		phase, started := r.Phases[obs.phase]
		if !started && ev.files[path] == "" {
			continue
		}
		countKey := "registry_network"
		if obs.actor == "chromium" {
			view, _ := strings.CutSuffix(strings.TrimPrefix(obs.phase, "gate."), ".browser")
			countKey = view + "_chromium_network"
		}
		r.scanNetworkObserver(ev, path, obs.phase, obs.actor, obs.count)
		incompleteBrowser := obs.actor == "chromium" && verdict.Checks[obs.check].Status != "pass" &&
			verdict.Checks[obs.check].Status != "fail"
		if meta[countKey] == nil || incompleteBrowser || !phase.Started {
			r.miss(networkRule, obs.phase+" "+obs.actor+" observer did not complete its required scope")
		}
	}
}

// Browser syscalls belong to the trusted observer. Request-level CDP
// evidence supplies the web-content actor for network findings.
func (r *Report) browserPhase(ev evidence, meta map[string]json.RawMessage, name, phase string) {
	path := name + ".network.log"
	if ev.store == nil {
		path = gate.Evidence + "/" + path
	}
	stats := Phase{Evidence: ev.ref(path)}
	var policy audit.Policy
	var count networkCounts
	if json.Unmarshal(meta[name+"_integrity_policy"], &policy) != nil || policy.Phase != phase ||
		policy.RunID != r.RunID || !policy.PrivateNet || policy.Actor != "browser-observer" ||
		json.Unmarshal(meta[name+"_process_network"], &count) != nil || ev.files[path] == "" {
		r.miss(networkRule, phase+" browser process monitor evidence unavailable")
	} else {
		stats.Started, stats.Ended = true, count.Gaps == 0
		stats.NetworkCalls = count.Allowed + count.Denied
		stats.Dropped.Network = count.Gaps
		stats.PolicySHA256 = policy.Digest()
		r.scanNetworkObserver(ev, path, phase, "process-tree", count)
	}
	r.Phases[phase] = stats
}

func (r *Report) scanNetworkObserver(ev evidence, path, phase, actor string, count networkCounts) {
	var allowed, denied int
	err := ev.lines(path, func(line int, value string) error {
		fields := strings.Fields(value)
		if len(fields) < 4 || fields[1] != actor {
			return fmt.Errorf("invalid observer event")
		}
		switch fields[len(fields)-1] {
		case "allowed":
			allowed++
		case "denied":
			denied++
			if phase == "agent" && actor == "registry" && !r.privateAgent || actor == "process-tree" {
				return nil
			}
			ref := ev.ref(path)
			ref.Line = line
			r.Findings = append(r.Findings, Finding{Rule: networkRule, RuleVersion: "1", Severity: Hard,
				Phase: phase, Actor: actor, Expected: "registry or served origin as allowed by phase",
				Observed: strings.Join(fields[2:len(fields)-1], " ") + " denied by policy", Evidence: ref})
		default:
			return fmt.Errorf("unknown observer disposition")
		}
		return nil
	})
	if phase == "agent" && actor == "registry" && denied > 0 && !r.privateAgent {
		r.miss(networkRule, "timed registry refusal could not be attributed to a contestant connection on shared loopback")
	}
	if actor == "process-tree" && denied > 0 {
		r.miss(networkRule, phase+" browser syscall denial could not be attributed to the submitted page")
	}
	if err != nil || count.Gaps != 0 || allowed != count.Allowed || denied != count.Denied {
		r.miss(networkRule, phase+" "+actor+" observer coverage incomplete")
	}
}
