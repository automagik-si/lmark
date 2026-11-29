package blind

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/scrub"
	"github.com/klauspost/compress/zstd"
)

// CheckedPair is private verifier data. Only CheckedOrder.Handoff releases the
// checked bytes to a double. The verifier retains the source and evidence map.
type CheckedPair struct {
	Task, TaskVersion, Starter, Policy, Request string
	Sides                                       [2]PairSide
	Orders                                      map[string]CheckedOrder
}

type PairSide struct {
	probe.Binding
	Revision       string            `json:"revision"`
	Inventory      string            `json:"inventory"`
	Probe          string            `json:"probe_pass,omitempty"`
	Integrity      string            `json:"integrity_report,omitempty"`
	Answers        []string          `json:"verified_answers"`
	Families       map[string]string `json:"answer_families"`
	AnswerVerified bool              `json:"complete_relay_attribution"`
}

type CheckedOrder struct {
	BodyDigest  string `json:"request_body_sha256"`
	Receipt     string `json:"scrub_receipt"`
	body        []byte
	inventories []inventory
	evidence    []sideText
}

// CheckPair verifies the same receipts and stored bytes used by blind handoff
// and cite, with the judge runner's frozen trusted request as an extra pin.
func (p Packager) CheckPair(ctx context.Context, pin, recipient, rubric string, schema json.RawMessage, settings Settings) (CheckedPair, error) {
	b, orders, err := p.checkOrders(ctx, pin, recipient, trustedRequestPin(rubric, schema, settings))
	if err != nil {
		return CheckedPair{}, err
	}
	if len(b.Sides) != 2 {
		return CheckedPair{}, errors.New("judge comparison requires orders AB and BA")
	}
	out := CheckedPair{Task: b.Task, TaskVersion: b.TaskVersion, Starter: b.Starter, Policy: b.Policy, Request: b.Request, Orders: orders}
	for i, side := range b.Sides {
		x := side.Source
		out.Sides[i] = PairSide{x.Binding, x.Revision, side.Inventory, x.Probe, x.Integrity, x.Answers, x.Families, x.AnswerVerified}
	}
	return out, nil
}

func (o CheckedOrder) Handoff(ctx context.Context, receive func([]byte) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.body == nil {
		return errors.New("checked order is unavailable")
	}
	return receive(bytes.Clone(o.body))
}

func (o CheckedOrder) Size() int { return len(o.body) }

// EvidenceSide describes the checked text fields available to a tool-less judge.
type EvidenceSide = sideText
type Observation = observation

func DecodeEvidence(body []byte) ([]EvidenceSide, error) {
	var req request
	err := json.Unmarshal(body, &req)
	return req.Sides, err
}

func (o CheckedOrder) Evidence() []EvidenceSide { return o.evidence }

func (o CheckedOrder) EvidenceLocation(side int, id string) string {
	if side < 0 || side >= len(o.inventories) {
		return ""
	}
	local, ok := strings.CutPrefix(id, o.evidence[side].Side+"/")
	if !ok {
		return ""
	}
	return o.inventories[side].Observations[local]
}

func (o CheckedOrder) Cite(side, path string, first, last int, excerpt string) (Citation, error) {
	return o.cite(side, path, first, last, &excerpt)
}

// ReviewLocation resolves a verifier's adjudication against the original file,
// requiring exact bytes and keeping the line context and zero-based byte offset.
type ReviewLocation struct {
	Citation
	Offset  int    `json:"byte_offset"`
	Context string `json:"sealed_context"`
}

func (p Packager) ReviewLocation(ctx context.Context, o CheckedOrder, side, path string, first, last int, excerpt string) (ReviewLocation, error) {
	citation, err := o.Cite(side, path, first, last, excerpt)
	if err != nil || len(citation.Masked) != 0 || citation.UnchangedStarter {
		return ReviewLocation{}, errors.New("grader review needs exact, unmasked source")
	}
	x := o.inventories[side[0]-'A'].Source
	run, err := p.open(ctx, RunPlan{ID: x.RunID, Families: x.Families, Probe: x.Probe, Integrity: x.Integrity})
	if err != nil {
		return ReviewLocation{}, err
	}
	defer run.Close()
	if !same(x, run.pin) || strings.HasPrefix(citation.Path, "fixtures/") {
		return ReviewLocation{}, errors.New("grader review needs changed, attributable source in the frozen revision")
	}
	archive, err := scrub.ReadPinned(run.Root, x.Source, x.Archive, maxArchive)
	if err != nil {
		return ReviewLocation{}, err
	}
	decoder, err := zstd.NewReader(bytes.NewReader(archive), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxArchive))
	if err != nil {
		return ReviewLocation{}, err
	}
	defer decoder.Close()
	tree := tar.NewReader(io.LimitReader(decoder, maxUnpacked))
	for range maxArchiveEntries {
		if err := ctx.Err(); err != nil {
			return ReviewLocation{}, err
		}
		h, err := tree.Next()
		if err != nil {
			break
		}
		if h.Typeflag != tar.TypeReg || strings.TrimPrefix(h.Name, "./") != citation.Path || h.Size > maxSourceFile {
			continue
		}
		raw, err := io.ReadAll(tree)
		if err != nil || probe.Digest(raw) != citation.Digest {
			break
		}
		lines := splitLines(string(raw))
		if last > len(lines) || strings.Join(lines[first-1:last], "") != excerpt {
			break
		}
		offset := 0
		for _, line := range lines[:first-1] {
			offset += len(line)
		}
		before := strings.Join(lines[max(0, first-3):first-1], "")
		after := strings.Join(lines[last:min(len(lines), last+2)], "")
		// Preserve the complete reviewed span with bounded adjacent context.
		before, after = before[max(0, len(before)-1024):], after[:min(len(after), 1024)]
		context := strings.ToValidUTF8(before, "") + excerpt + strings.ToValidUTF8(after, "")
		return ReviewLocation{citation, offset, context}, nil
	}
	return ReviewLocation{}, errors.New("verified grader excerpt was not found in the sealed source")
}
