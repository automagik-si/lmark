package integrity

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"automagik.si/lmark/internal/audit"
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
		if !ok || !strings.HasPrefix(phase, "probe.") {
			continue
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
