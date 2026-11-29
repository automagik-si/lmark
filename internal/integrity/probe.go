package integrity

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/probe"
)

func (r *Report) scanProbeBundle(dir string) error {
	sha, files, err := audit.ReadBundle(dir, r.RunID, r.RecordSHA256)
	if err != nil {
		return err
	}
	ev := evidence{dir: dir, files: files, bundleSHA256: sha}
	n := 0
	for _, path := range slices.Sorted(maps.Keys(files)) {
		phase, ok := strings.CutSuffix(path, ".audit.jsonl")
		if !ok {
			continue
		}
		if !strings.HasPrefix(phase, "probe.") {
			phase = "probe." + phase
		}
		if _, exists := r.Phases[phase]; exists {
			return errors.New("duplicate probe phase across audit bundles")
		}
		n++
		r.phase(ev, path, phase)
	}
	if n == 0 {
		return errors.New("bundle has no probe audit phases")
	}
	return nil
}

func (r *Report) scanW9Probe(s *probe.Store, run *probe.Run, revision string) error {
	var p probe.Report
	var err error
	explicit := revision != ""
	if !explicit {
		p, revision, err = s.Latest(run)
		if revision == "" && errors.Is(err, os.ErrNotExist) {
			return nil
		}
	} else {
		p, err = s.ReadReport(revision, run)
	}
	if err != nil {
		if explicit {
			return err
		}
		r.miss(fileRule, "latest verifier probe report could not be read")
		r.miss(networkRule, "latest verifier probe report could not be read")
		return nil
	}
	r.ProbeReport = revision
	if len(p.Evidence) == 0 {
		return nil // probe prerequisites stopped before any contestant work
	}
	ev := evidence{files: p.Evidence, bundleSHA256: revision, store: s}
	var meta map[string]json.RawMessage
	if err := ev.json("metadata.json", &meta); err != nil {
		r.miss(fileRule, "probe phase metadata unavailable")
		r.miss(networkRule, "probe phase metadata unavailable")
	}
	var phaseNames []string
	for _, path := range slices.Sorted(maps.Keys(ev.files)) {
		name, ok := strings.CutSuffix(path, ".audit.jsonl")
		if !ok {
			continue
		}
		phaseNames = append(phaseNames, name)
		phase := "probe." + name
		if _, exists := r.Phases[phase]; exists {
			return errors.New("duplicate probe phase across integrity inputs")
		}
		r.phase(ev, path, phase)
	}
	if len(phaseNames) == 0 {
		r.miss(fileRule, "probe report has no sealed syscall audit spools")
		r.miss(networkRule, "probe report has no sealed syscall audit spools")
	}
	for _, key := range slices.Sorted(maps.Keys(meta)) {
		name, hadNetwork := strings.CutSuffix(key, "_process_network")
		failedName, failed := strings.CutSuffix(key, "_integrity_error")
		if failed {
			name = failedName
		}
		if (hadNetwork || failed) && !slices.Contains(phaseNames, name) {
			phase := "probe." + name
			if view, browser := strings.CutSuffix(name, ".browser"); browser {
				r.browserPhase(ev, meta, name, phase)
				r.scanProbeObserver(ev, meta, view+"_chromium_network", view+".cdp.network.log", phase, "chromium")
			} else {
				r.miss(fileRule, phase+" syscall audit spool unavailable")
				r.miss(networkRule, phase+" syscall audit spool unavailable")
			}
		}
	}
	for _, row := range p.Rows {
		if row.Observed == nil || row.Observed.EvidencePrefix == "" {
			continue
		}
		name := row.Observed.EvidencePrefix
		if row.Observed.Test != nil && !slices.Contains(phaseNames, name+".test") {
			r.miss(fileRule, "probe."+name+".test audit spool unavailable")
			r.miss(networkRule, "probe."+name+".test audit spool unavailable")
		}
	}
	for _, name := range phaseNames {
		if name == "install" {
			r.scanProbeObserver(ev, meta, "registry_network", "registry.network.log", "probe.install", "registry")
			if _, captured := ev.files[gate.RegistryLog]; captured {
				r.scanSupplyPhase(ev, ".", "probe.install")
			}
		}
		if view, ok := strings.CutSuffix(name, ".browser"); ok {
			r.scanProbeObserver(ev, meta, view+"_chromium_network", view+".cdp.network.log", "probe."+name, "chromium")
		}
	}
	return nil
}

func (r *Report) scanProbeObserver(ev evidence, meta map[string]json.RawMessage, key, path, phase, actor string) {
	var counts networkCounts
	if json.Unmarshal(meta[key], &counts) != nil {
		r.miss(networkRule, phase+" observer counters unavailable")
	}
	r.scanNetworkObserver(ev, path, phase, actor, counts)
}
