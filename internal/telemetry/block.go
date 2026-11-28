package telemetry

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"regexp"
)

// The telemetry block of RFC-0006 sections 2-7, with the field names and shapes of the measurements/1 schema
// (schemas/measurements-1.schema.json on W1's branch). Every field is nullable; a null has a `missing` entry.

type WallSplit struct {
	Prefill *float64 `json:"prefill"`
	Decode  *float64 `json:"decode"`
	Tool    *float64 `json:"tool"`
	Idle    *float64 `json:"idle"`
}

type Busy struct {
	Prefill *float64 `json:"prefill"`
	Decode  *float64 `json:"decode"`
	Tool    *float64 `json:"tool"`
}

type Tokens struct {
	Input           *int64 `json:"input"`
	CacheRead       *int64 `json:"cache_read"`
	CacheWrite      *int64 `json:"cache_write"`
	Output          *int64 `json:"output"`
	Reasoning       *int64 `json:"reasoning"`
	PrefillComputed *int64 `json:"prefill_computed"`
	PrefillCached   *int64 `json:"prefill_cached"`
}

type RequestItem struct {
	Start        *string `json:"start"`
	FirstToken   *string `json:"first_token"`
	End          *string `json:"end"`
	PromptTokens *int64  `json:"prompt_tokens"`
	OutputTokens *int64  `json:"output_tokens"`
}

type Requests struct {
	Count *int64        `json:"count"`
	Items []RequestItem `json:"items"`
}

type TurnItem struct {
	TTFTS           *float64 `json:"ttft_s"`
	PrefillComputed *int64   `json:"prefill_computed"`
	PrefillCached   *int64   `json:"prefill_cached"`
	DecodeTokS      *float64 `json:"decode_tok_s"`
}

type Turns struct {
	Count *int64     `json:"count"`
	Items []TurnItem `json:"items"`
}

type Counted struct {
	Count      *int64   `json:"count"`
	Timestamps []string `json:"timestamps"`
}

type SubagentItem struct {
	Role   *string `json:"role"`
	Start  *string `json:"start"`
	End    *string `json:"end"`
	Tokens *int64  `json:"tokens"`
}

type Subagents struct {
	Count *int64         `json:"count"`
	Items []SubagentItem `json:"items"`
}

type PerCard struct {
	Index int      `json:"index"`
	J     *float64 `json:"j"`
}

type CardJ struct {
	Total   *float64  `json:"total"`
	PerCard []PerCard `json:"per_card"`
}

type IdleW struct {
	Index int      `json:"index"`
	W     *float64 `json:"w"`
}

type Energy struct {
	CardJ   *CardJ   `json:"card_j"`
	CardKWh *float64 `json:"card_kwh"`
	IdleW   []IdleW  `json:"idle_w"`
	Scope   *string  `json:"scope"`
}

type CrossCheck struct {
	Field      string             `json:"field"`
	Values     map[string]float64 `json:"values"`
	Difference *float64           `json:"difference"`
	Note       *string            `json:"note"`
}

// Block is the record's `telemetry` object.
type Block struct {
	WallSplitS        *WallSplit        `json:"wall_split_s"`
	BusyS             *Busy             `json:"busy_s"`
	SplitVersion      *string           `json:"split_version"`
	Tokens            *Tokens           `json:"tokens"`
	CacheHitRate      *float64          `json:"cache_hit_rate"`
	Requests          *Requests         `json:"requests"`
	Turns             *Turns            `json:"turns"`
	PeakContextTokens *int64            `json:"peak_context_tokens"`
	Compactions       *Counted          `json:"compactions"`
	Subagents         *Subagents        `json:"subagents"`
	Preemptions       *int64            `json:"preemptions"`
	KVPeakFraction    *float64          `json:"kv_peak_fraction"`
	EngineRestarts    *Counted          `json:"engine_restarts"`
	OOMEvents         *int64            `json:"oom_events"`
	RelayDrops        *int64            `json:"relay_drops"`
	Energy            *Energy           `json:"energy"`
	Exclusive         *bool             `json:"exclusive"`
	Sources           map[string]string `json:"sources"`
	CrossChecks       []CrossCheck      `json:"cross_checks"`
}

// Missing is one null-rule entry (RFC-0002 section 2).
type Missing struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// builder collects sources, cross-checks and null reasons while the block is filled.
type builder struct {
	reasons map[string]string // dotted path, or with [*] for every list item
	sources map[string]string
	checks  []CrossCheck
}

func newBuilder() *builder {
	return &builder{reasons: map[string]string{}, sources: map[string]string{}}
}

func (b *builder) why(path, reason string) {
	if _, ok := b.reasons[path]; !ok && reason != "" {
		b.reasons[path] = reason
	}
}

func (b *builder) src(path, source string) { b.sources[path] = source }

type nv struct {
	name string
	v    *float64
}

// check records a comparison of two or more numeric sources; the first value is the chosen one.
// difference = chosen - the next one; the note starts with "agree" or "disagree" (exact match).
func (b *builder) check(field, note string, vals ...nv) { b.checkTol(field, note, 0, vals...) }

// checkTol is check with a tolerance: |difference| <= tol agrees, and the note states the tolerance.
func (b *builder) checkTol(field, note string, tol float64, vals ...nv) {
	var have []nv
	for _, x := range vals {
		if x.v != nil && !math.IsNaN(*x.v) {
			have = append(have, x)
		}
	}
	if len(have) < 2 {
		return
	}
	m := map[string]float64{}
	for _, x := range have {
		m[x.name] = round(*x.v, 6)
	}
	diff := round(*have[0].v-*have[1].v, 6)
	tag := "agree"
	if math.Abs(diff) > tol+1e-6 {
		tag = "disagree"
	}
	if tol > 0 {
		tag += " (tolerance " + fmtF(round(tol, 3)) + ")"
	}
	b.checks = append(b.checks, CrossCheck{Field: field, Values: m, Difference: &diff, Note: ptr(tag + ": " + note)})
}

var reIndex = regexp.MustCompile(`\[\d+\]`)

// missing walks the marshalled block in document order and returns one entry per null. The maps `sources` and
// `cross_checks` at the top are not walked. A null inside a list item uses its index, e.g.
// telemetry.requests.items[3].first_token; a reason registered for items[*] applies to every index.
func (b *builder) missing(blockJSON []byte) []Missing {
	dec := json.NewDecoder(bytes.NewReader(blockJSON))
	dec.UseNumber()
	var out []Missing
	var walk func(path string, top bool) error
	walk = func(path string, top bool) error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				for dec.More() {
					kt, err := dec.Token()
					if err != nil {
						return err
					}
					k := kt.(string)
					if top && (k == "sources" || k == "cross_checks") {
						if err := skipValue(dec); err != nil {
							return err
						}
						continue
					}
					p := k
					if path != "" {
						p = path + "." + k
					}
					if err := walk(p, false); err != nil {
						return err
					}
				}
				_, err = dec.Token()
				return err
			case '[':
				for i := 0; dec.More(); i++ {
					if err := walk(sprintf("%s[%d]", path, i), false); err != nil {
						return err
					}
				}
				_, err = dec.Token()
				return err
			}
		case nil:
			reason := b.reasons[path]
			if reason == "" {
				reason = b.reasons[reIndex.ReplaceAllString(path, "[*]")]
			}
			if reason == "" {
				reason = "not measured"
			}
			out = append(out, Missing{Field: "telemetry." + path, Reason: reason})
		}
		return nil
	}
	if err := walk("", true); err != nil && err != io.EOF {
		out = append(out, Missing{Field: "telemetry", Reason: "internal: " + errText(err)})
	}
	return out
}

func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
		if depth == 0 {
			return nil
		}
	}
}
