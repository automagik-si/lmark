package scrub

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/probe"
)

const reportGroup = "scrub/reports"

type Input struct {
	Path        string `json:"path"`
	Source      string `json:"source"`
	SHA256      string `json:"sha256"`
	Kind        string `json:"kind"`
	MediaIndex  string `json:"media_index,omitempty"`
	MediaReview string `json:"media_review,omitempty"`
}

type ToolPin struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type Plan struct {
	Version       string            `json:"version"`
	Inputs        []Input           `json:"inputs"`
	Replay        bool              `json:"replay"`
	WithholdMedia string            `json:"withhold_media_reason"`
	Target        string            `json:"target"`
	BrandSubset   string            `json:"brand_subset"`
	Destinations  map[string]string `json:"public_destinations"`
	OMP           ToolPin           `json:"omp"`
	Clearance     string            `json:"clearance"`
	Container     string            `json:"container_clearance"`
	Integrity     string            `json:"integrity_report"`
	MediaTools    string            `json:"media_tools_sha256,omitempty"`
}

type Options struct {
	RunDir, RunID   string
	Verifier, Stage *probe.Store
	Plan            Plan
	Dictionary      Dictionary
	Aliases         map[string][]string
	ScannerDigest   string
	Verify          VerifySeal
}

type Entry struct {
	Path   string `json:"path"`
	Size   int64  `json:"bytes"`
	Digest string `json:"sha256"`
}

type ReplayEvidence struct {
	Binary     string `json:"binary_sha256"`
	Version    string `json:"version"`
	Source     string `json:"source_sha256"`
	Anonymized string `json:"anonymized_sha256"`
	HTML       string `json:"html_sha256,omitempty"`
}

type Report struct {
	Version             string           `json:"version"`
	PolicyVersion       string           `json:"policy_version"`
	ScannerDigest       string           `json:"scanner_sha256"`
	PolicyDigest        string           `json:"policy_sha256,omitempty"`
	Measurements        string           `json:"measurements_sha256,omitempty"`
	Manifest            string           `json:"manifest_sha256,omitempty"`
	Revision            string           `json:"record_revision,omitempty"`
	Seal                string           `json:"seal_sha256,omitempty"`
	Isolation           string           `json:"isolation,omitempty"`
	RunOfficial         bool             `json:"run_official"`
	EnvironmentOfficial bool             `json:"environment_official"`
	ContainerEligible   bool             `json:"container_eligible"`
	Clearance           string           `json:"clearance_sha256,omitempty"`
	ContainerClearance  string           `json:"container_clearance_sha256,omitempty"`
	Integrity           string           `json:"integrity_sha256,omitempty"`
	InventoryDigest     string           `json:"inventory_sha256,omitempty"`
	Inventory           []Entry          `json:"inventory,omitempty"`
	Media               string           `json:"media"`
	MediaScans          []MediaEvidence  `json:"media_scans,omitempty"`
	Replay              []ReplayEvidence `json:"replay,omitempty"`
	Findings            []Finding        `json:"findings"`
	Exit                int              `json:"exit"`
}

type candidate struct {
	opts Options
	scanner
	inventory  []Entry
	expected   map[string]Entry
	written    int
	replays    map[string]bool
	referenced map[string][]reference
	mediaItems map[string]Input
	frames     map[string]inspectedFrame
}

func newCandidate(o Options) *candidate {
	o.Dictionary = o.Dictionary.normalized()
	return &candidate{opts: o, scanner: scanner{o.Dictionary, &Report{
		Version: scannerVersion, PolicyVersion: policyVersion, ScannerDigest: o.ScannerDigest,
		Media: "none included", Findings: []Finding{}}, maxScan, 0},
		expected: map[string]Entry{}, replays: map[string]bool{}, referenced: map[string][]reference{},
		mediaItems: map[string]Input{}, frames: map[string]inspectedFrame{}}
}

func (c *candidate) audit(sum string) audit {
	return audit{scanner: &c.scanner, sum: sum, seen: map[string]bool{}}
}

// Stage derives the candidate and retains a private report even when it fails.
func Stage(ctx context.Context, o Options) (*Report, string, error) {
	c := newCandidate(o)
	s, evidence := c.source(ctx)
	if s != nil {
		defer s.root.Close()
		c.stage(ctx, s, evidence)
	}
	c.inventory, _ = c.readInventory(ctx, true)
	if len(c.inventory) != 0 {
		c.report.InventoryDigest, _ = jcs.SHA256Key(c.inventory)
	}
	if evidence.Inventory != "" && evidence.Inventory != c.report.InventoryDigest {
		c.audit("").finding(matchRule{clearance, "rejected-brand", "brand clearance does not cover the rendered candidate"}, "clearance")
	}
	if ctx.Err() != nil {
		c.audit("").gap("interrupted", "scan", "scanner interrupted")
	}
	if len(c.mediaItems) > 0 {
		c.report.Media = "blocked"
		if c.report.Exit == 0 {
			c.report.Media = "cleared"
		}
	}
	if c.report.Exit == 0 {
		// Only the digest is recorded for blocked candidates, so reports
		// never reproduce a matched pathname.
		c.report.Inventory = c.inventory
	}
	pin, err := o.Verifier.Put(reportGroup, c.report)
	if err != nil {
		c.report.Exit = 2
		return c.report, "", errors.New("private report could not be saved")
	}
	return c.report, pin, nil
}

func planPolicy(o Options) any {
	// Rendered clearance is recorded beside the inventory. Its receipt
	// cannot affect the candidate digest which the clearance approves.
	p := o.Plan
	p.Clearance = ""
	return struct {
		Plan       Plan
		Dictionary Dictionary
		Aliases    map[string][]string
	}{p, o.Dictionary, o.Aliases}
}

func (c *candidate) source(ctx context.Context) (*source, clearanceEvidence) {
	var evidence clearanceEvidence
	a := c.audit("")
	p := c.opts.Plan
	if err := validatePlan(p); err != nil {
		a.gap("plan", "plan", err.Error())
		return nil, evidence
	}
	c.report.PolicyDigest, _ = jcs.SHA256Key(planPolicy(c.opts))
	s, err := openSource(ctx, c.opts)
	if err != nil {
		a.gap("source-record", "record", err.Error())
		return nil, evidence
	}
	if c.opts.RunID != "" && c.opts.RunID != stringField(block(s.record, "run"), "id") {
		s.root.Close()
		a.gap("source-record", "record", "source record does not match requested run")
		return nil, evidence
	}
	c.report.Measurements, c.report.Manifest, c.report.Seal, c.report.Revision = s.measurement, s.manifest, s.seal, s.revision
	c.report.RunOfficial, c.report.EnvironmentOfficial = s.runOfficial, s.envOfficial
	c.report.Isolation = s.isolation
	if p.Clearance != "" {
		if err := readObject(c.opts.Verifier.Root, "scrub/clearance", p.Clearance, &evidence, true); err != nil {
			a.gap("clearance-evidence", "clearance", "brand clearance receipt is missing or unreadable")
		} else if evidence.Version != "brand-clearance/1" || evidence.Target != p.Target ||
			evidence.Subset != p.BrandSubset || !digestRE.MatchString(evidence.Subset) {
			a.finding(matchRule{clearance, "rejected-brand", "brand clearance does not cover target or subset"}, "clearance")
			evidence = clearanceEvidence{}
		} else {
			c.report.Clearance = p.Clearance
		}
	}
	if p.Container != "" {
		var proof containerEvidence
		if err := readObject(c.opts.Verifier.Root, "scrub/container", p.Container, &proof, true); err != nil {
			a.gap("container-evidence", "container", "container clearance receipt is missing or unreadable")
		} else {
			c.report.ContainerClearance = p.Container
			c.report.ContainerEligible = s.containerEligible(proof)
		}
	}
	return s, evidence
}

func validatePlan(p Plan) error {
	if p.Version != "scrub-plan/1" || len(p.Inputs) > maxItems || len(p.Destinations) > maxItems ||
		p.MediaTools != "" && !digestRE.MatchString(p.MediaTools) {
		return errors.New("publication inventory plan is missing or unsupported")
	}
	seen := map[string]bool{"result.json": true, "integrity.json": true, "withheld-media.txt": true}
	for _, item := range p.Inputs {
		if !safePath(item.Path) || !safePath(item.Source) || seen[item.Path] ||
			strings.HasPrefix(item.Path, "replay/") || item.Path == "replay" || !digestRE.MatchString(item.SHA256) {
			return errors.New("inventory has invalid, reserved or duplicate paths")
		}
		seen[item.Path] = true
		switch item.Kind {
		case "media":
			if item.MediaIndex != "" && !digestRE.MatchString(item.MediaIndex) ||
				item.MediaReview != "" && !digestRE.MatchString(item.MediaReview) {
				return errors.New("inventory item has an invalid media evidence pin")
			}
		case "methodology", "report", "source", "explorer", "asset", "caption":
			if item.MediaIndex != "" || item.MediaReview != "" {
				return errors.New("media evidence belongs on a declared media item")
			}
		default:
			return errors.New("inventory item kind is unsupported")
		}
	}
	return nil
}

func (c *candidate) stage(ctx context.Context, s *source, evidence clearanceEvidence) {
	p := c.opts.Plan
	a := c.audit(s.measurement)
	result, err := s.result(c.opts.Aliases)
	if err != nil {
		a.gap("alias", "record", err.Error())
	} else {
		c.write("result.json", result, false)
	}
	if p.Integrity != "" {
		result, err := s.integrityReport(c.opts.Verifier.Root, p.Integrity)
		if err != nil {
			a.gap("integrity-evidence", "record/integrity", err.Error())
		} else {
			c.report.Integrity = p.Integrity
			c.write("integrity.json", result, false)
		}
	}
	if p.WithholdMedia != "" {
		c.report.Media = "withheld"
		c.write("withheld-media.txt", []byte(p.WithholdMedia+"\n"), false)
	}
	privateArtifacts := s.privateArtifactDigests()
	for i, item := range p.Inputs {
		loc := fmt.Sprintf("input:%d", i+1)
		if item.Kind == "media" {
			c.mediaItems[item.Path] = item
		}
		b, err := readFile(c.opts.Verifier.Root, "scrub/inputs/"+item.Source, maxFile)
		a := c.audit(item.SHA256)
		if err != nil || digest(b) != item.SHA256 {
			a.gap("input", loc, "declared input is missing, unreadable or has changed")
			continue
		}
		if privateArtifacts[item.SHA256] || item.SHA256 == p.Integrity ||
			item.SHA256 == p.Container || item.SHA256 == p.Clearance {
			a.finding(matchRule{clearance, "private-source", "private evidence cannot enter the candidate inventory"}, loc)
			continue
		}
		if evidence.Source[item.Source] != item.SHA256 {
			a.finding(matchRule{clearance, "rejected-brand", "source bytes lack clearance for intended use"}, loc)
		}
		c.write(item.Path, b, false)
	}
	if p.Replay {
		c.stageReplays(ctx, s)
	}
}

func (c *candidate) write(name string, b []byte, replay bool) {
	a := c.audit(digest(b))
	if _, exists := c.expected[name]; exists || len(c.expected) >= maxItems || c.written+len(b) > maxScan {
		a.gap("inventory", "stage", "duplicate path or inventory limit reached")
		return
	}
	if err := c.opts.Stage.MkdirAll(path.Dir(name), 0o700); err != nil {
		a.gap("stage-write", "stage", "could not create stage directory")
		return
	}
	f, err := c.opts.Stage.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		a.gap("stage-write", "stage", "could not create staged artifact")
		return
	}
	_, err = f.Write(b)
	if errors.Join(err, f.Sync(), f.Close()) != nil {
		a.gap("stage-write", "stage", "could not write staged artifact")
		return
	}
	c.written += len(b)
	c.expected[name] = Entry{name, int64(len(b)), a.sum}
	c.replays[name] = replay
}

func (c *candidate) readInventory(ctx context.Context, scan bool) ([]Entry, error) {
	var items []Entry
	available := map[string]bool{}
	dirs := map[string]bool{}
	ownedDirs := map[string]bool{}
	remaining := maxScan
	err := fs.WalkDir(c.opts.Stage.FS(), ".", func(name string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if !safePath(name) || len(items)+len(dirs) >= maxItems {
			return errors.New("stage traversal limit")
		}
		if d.IsDir() {
			dirs[name] = true
			info, err := d.Info()
			if err != nil || info.Mode().Perm() != 0o700 {
				return errors.New("stage directory has unsafe mode")
			}
			return nil
		}
		b, err := readFile(c.opts.Stage.Root, name, min(maxFile, remaining))
		if err != nil {
			return err
		}
		remaining -= len(b)
		item := Entry{name, int64(len(b)), digest(b)}
		items = append(items, item)
		available[name] = true
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			ownedDirs[p] = true
		}
		if scan {
			loc := fmt.Sprintf("item:%d", len(items))
			a := c.audit(item.Digest)
			same := c.expected[name] == item
			if !same {
				a.gap("stage-changed", loc, "candidate differs from declared staged bytes")
			}
			a.mockPaths = c.replays[name]
			a.text([]byte(name), loc+"/path", 0)
			a.ref = func(value, where, sri string) {
				c.referenced[name] = append(c.referenced[name], reference{value, where, sri})
			}
			if spec, media := c.mediaItems[name]; media && same {
				format := stagedMediaFormat(name, b)
				if format == ".png" {
					a.media(format, b, loc, 1)
				}
				c.inspectMedia(ctx, spec, b, format, loc)
			} else {
				a.content(name, b, loc, 0, c.replays[name], name == "result.json")
			}
		}
		return nil
	})
	slices.SortFunc(items, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	for dir := range dirs {
		if !ownedDirs[dir] {
			err = errors.New("stage contains undeclared directories")
		}
	}
	if scan {
		if err != nil || len(items) != len(c.expected) || !available["result.json"] {
			c.audit("").gap("inventory", "stage", "staged inventory is incomplete or unreadable")
		}
		for _, item := range items {
			for _, ref := range c.referenced[item.Path] {
				c.checkLink(item, ref, available)
			}
		}
		// Read the exact tree again without scanning. A changed file, extra
		// path or unreadable item while scanning is an incomplete scan.
		fresh, recheckErr := c.readInventory(ctx, false)
		if recheckErr != nil || !slices.Equal(items, fresh) {
			c.audit("").gap("stage-changed", "stage", "candidate changed during scan")
		}
	}
	return items, err
}

func (c *candidate) checkLink(item Entry, ref reference, inventory map[string]bool) {
	value := strings.TrimSpace(ref.value)
	a := c.audit(item.Digest)
	if strings.HasPrefix(strings.ToLower(value), "data:") {
		if !strings.Contains(value, ",") {
			a.gap("decode", ref.location, "malformed data URL dependency")
		}
		return // The scanner decodes data URLs at the content and attribute sites.
	}
	if u, err := url.Parse(value); err == nil && c.opts.Plan.WithholdMedia != "" && mediaFormat(strings.ToLower(path.Ext(u.Path)), nil) != "" {
		a.finding(matchRule{clearance, "withheld-media-link", "candidate still links to withheld media"}, ref.location)
	}
	if dest, local := localLink(item.Path, value); local && inventory[dest] && (ref.sri == "" || ref.sri == localDependency) {
		return
	}
	u, err := url.Parse(value)
	if approved, ok := c.opts.Plan.Destinations[value]; ok && err == nil && u.Scheme == "https" &&
		u.Hostname() != "" && u.User == nil && (ref.sri == "" || validSRI(ref.sri) && approved == ref.sri) {
		return
	}
	a.finding(matchRule{clearance, "undeclared-link", "dependency is outside the approved publication inventory"}, ref.location)
}

// Check verifies the persisted receipt and exact candidate bytes at handoff.
// When release is true it also applies the container and brand queue gates.
func Check(ctx context.Context, o Options, pin string, release bool) (int, error) {
	var report Report
	if err := readObject(o.Verifier.Root, reportGroup, pin, &report, true); err != nil ||
		report.Version != scannerVersion || report.PolicyVersion != policyVersion ||
		report.ScannerDigest != o.ScannerDigest || report.Exit < 0 || report.Exit > 2 {
		return 2, errors.New("missing, changed or unsupported scrub report")
	}
	if report.Exit != 0 {
		return report.Exit, errors.New("scrub report did not clear the candidate")
	}
	c := newCandidate(o)
	s, evidence := c.source(ctx)
	if s == nil {
		return 2, errors.New("source for scrub handoff is unavailable")
	}
	defer s.root.Close()
	if c.report.Exit == 2 || report.PolicyDigest != c.report.PolicyDigest ||
		report.Measurements != s.measurement || report.Manifest != s.manifest || report.Seal != s.seal || report.Revision != s.revision {
		return 2, errors.New("source or scan policy changed since scrub")
	}
	got, err := c.readInventory(ctx, false)
	pin, digestErr := jcs.SHA256Key(got)
	if err != nil || digestErr != nil || !slices.Equal(got, report.Inventory) || pin != report.InventoryDigest ||
		len(got) == 0 || len(report.Findings) != 0 || ctx.Err() != nil {
		return 2, errors.New("candidate inventory changed since scrub")
	}
	if err := c.checkMediaHandoff(ctx, report, got); err != nil {
		return 2, err
	}
	if !release {
		return 0, nil
	}
	mediaReady := o.Plan.WithholdMedia != "" || report.Media == "cleared"
	if c.report.Exit != 0 || !c.report.ContainerEligible || c.report.Clearance == "" || c.report.Clearance != report.Clearance || evidence.Inventory != pin ||
		o.Plan.Target == "" || !mediaReady || report.Integrity == "" {
		return 1, errors.New("candidate did not pass the container and brand release queue gates")
	}
	return 0, nil
}

// StagePath permits independent stage directories and keeps a stage away from
// verifier policy and report files when it is inside the verifier root.
func StagePath(verifier, requested string) (string, error) {
	full, err := filepath.Abs(requested)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(full))
	if err != nil {
		return "", err
	}
	full = filepath.Join(parent, filepath.Base(full))
	within := func(dir, child string) bool {
		rel, err := filepath.Rel(dir, child)
		return err == nil && filepath.IsLocal(rel)
	}
	if within(full, verifier) || within(verifier, full) &&
		(!within(filepath.Join(verifier, "scrub", "stages"), full) || full == filepath.Join(verifier, "scrub", "stages")) {
		return "", errors.New("stage overlaps private verifier policy or reports")
	}
	return full, nil
}

func protectedJSON(root *os.Root, name string, dst any) error {
	info, err := regular(root, name)
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0o600 {
		return errors.New("private config must have mode 0600")
	}
	b, err := readFile(root, name, 2<<20)
	if err != nil {
		return err
	}
	return decodeJSON(b, dst, true)
}

// ReadConfig loads explicit verifier-private policy inputs. Supplemental terms
// are optional for private checks, and operators provision the hidden/brand
// term set before release clearance.
func ReadConfig(o *Options, plan string) error {
	if plan != "" {
		if err := protectedJSON(o.Verifier.Root, "scrub/plans/"+plan, &o.Plan); err != nil {
			return errors.New("private publication plan could not be read")
		}
	}
	var configured Dictionary
	if err := protectedJSON(o.Verifier.Root, "scrub/dictionary.json", &configured); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.New("private match dictionary could not be read")
	}
	o.Dictionary.Infrastructure = append(o.Dictionary.Infrastructure, configured.Infrastructure...)
	o.Dictionary.Identity = append(o.Dictionary.Identity, configured.Identity...)
	o.Dictionary.Restricted = append(o.Dictionary.Restricted, configured.Restricted...)
	var aliases map[string][]string
	if err := protectedJSON(o.Verifier.Root, "scrub/aliases.json", &aliases); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.New("private alias map could not be read")
	}
	for alias, names := range aliases {
		if !roleAlias.MatchString(alias) {
			return errors.New("private alias map contains unsupported aliases")
		}
		o.Aliases[alias] = append(o.Aliases[alias], names...)
	}
	return nil
}

// StageIsEmpty ensures the CLI never overwrites a previous candidate.
func StageIsEmpty(root *os.Root) bool {
	entries, err := fs.ReadDir(root.FS(), ".")
	return err == nil && len(entries) == 0
}

func SafePlanName(name string) bool { return name == "" || safePath(name) && path.Base(name) == name }
