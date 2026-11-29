package blind

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"automagik.si/lmark/internal/scrub"
)

// Handoff verifies the complete comparison before passing the exact stored
// bytes of the requested order to an in-process private rehearsal double.
func (p Packager) Handoff(ctx context.Context, pin, recipient, order string, receive func([]byte) error) error {
	body, _, err := p.checked(ctx, pin, recipient, order)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return receive(body)
}

func (p Packager) checked(ctx context.Context, pin, recipient, selected string) ([]byte, []inventory, error) {
	_, orders, err := p.checkOrders(ctx, pin, recipient, "")
	if err != nil {
		return nil, nil, err
	}
	order, ok := orders[selected]
	if !ok {
		return nil, nil, errors.New("requested order is unavailable")
	}
	return order.body, order.inventories, nil
}

func (p Packager) checkOrders(ctx context.Context, pin, recipient, expectedRequest string) (Package, map[string]CheckedOrder, error) {
	bundle, err := p.loadPackage(pin)
	if err != nil || bundle.Recipient != recipient || expectedRequest != "" && bundle.Request != expectedRequest {
		return Package{}, nil, errors.New("private package or recipient does not match")
	}
	dictionary := joinDictionary(p.Dictionary, bundle.Terms)
	if p.policy(dictionary) != bundle.Policy {
		return Package{}, nil, errors.New("judge text policy changed after scanning")
	}
	all := make([]inventory, 0, len(bundle.Sides))
	for _, side := range bundle.Sides {
		x := side.Source
		run, err := p.open(ctx, RunPlan{ID: x.RunID, Families: x.Families, Probe: x.Probe, Integrity: x.Integrity})
		if err != nil {
			return Package{}, nil, err
		}
		dictionary.Identity = append(dictionary.Identity, run.identity...)
		run.Close()
		inv, err := readObject[inventory](p.Store, inventories, side.Inventory, 16<<20)
		if err != nil || inv.Version != Version || inv.View != View || inv.Transformation != Transformation ||
			x.Starter != bundle.Starter || x.TaskVersion != bundle.TaskVersion || !same(x, run.pin) || !same(x, inv.Source) {
			return Package{}, nil, errors.New("source revision or blind inventory changed after scanning")
		}
		all = append(all, inv)
	}
	scanPolicy := scrub.JudgeDictionaryPin(dictionary)
	checked := make(map[string]CheckedOrder, len(bundle.Orders))
	for _, order := range orders(len(bundle.Sides)) {
		rec, err := readObject[receipt](p.Store, receipts, bundle.Orders[order.name], 16<<20)
		if err != nil || rec.Version != Version || rec.View != View || rec.Order != order.name ||
			rec.Recipient != recipient || rec.Policy != bundle.Policy || rec.Request != bundle.Request || rec.Starter != bundle.Starter ||
			rec.Scan.Exit != 0 || !scrub.ClearedJudgeReport(rec.Scan, p.ScannerDigest, scanPolicy) || rec.Body.Path != "request.json" {
			return Package{}, nil, errors.New("judge body is missing a matching clean scrub receipt")
		}
		var want []packageSide
		var invs []inventory
		for _, i := range order.indices {
			want, invs = append(want, bundle.Sides[i]), append(invs, all[i])
		}
		if !same(rec.Sides, want) {
			return Package{}, nil, errors.New("scrub receipt differs from the verified order and inventories")
		}
		raw, err := scrub.ReadPinned(p.Store.Root, objectPath(bodies, rec.Body.Digest), rec.Body.Digest, MaxBody)
		if err != nil || int64(len(raw)) != rec.Body.Size {
			return Package{}, nil, errors.New("checked request body changed after scanning")
		}
		var req request
		if json.Unmarshal(raw, &req) != nil || req.Version != "judge-request/1" || req.View != View || req.Task != bundle.Task ||
			req.Instructions != instructions || trustedRequestPin(req.Rubric, req.Schema, req.Settings) != bundle.Request ||
			req.Tools == nil || len(req.Tools) != 0 || len(req.Sides) != len(want) {
			return Package{}, nil, errors.New("request differs from the private judge view")
		}
		for i, side := range req.Sides {
			if side.Side != string(rune('A'+i)) || side.Handle != want[i].Handle || !invs[i].matches(side) {
				return Package{}, nil, errors.New("request source or result differs from the inventory")
			}
		}
		checked[order.name] = CheckedOrder{body: raw, inventories: invs, evidence: req.Sides, BodyDigest: rec.Body.Digest, Receipt: bundle.Orders[order.name]}
	}
	if err := ctx.Err(); err != nil {
		return Package{}, nil, err
	}
	return bundle, checked, nil
}

func (p Packager) loadPackage(pin string) (Package, error) {
	b, err := readObject[Package](p.Store, packages, pin, 16<<20)
	if err != nil || b.Version != Version || b.View != View || b.Eligibility != eligibility ||
		len(b.Orders) == 0 || len(b.Orders) != len(orders(len(b.Sides))) || !label(b.Task) || !label(b.Recipient) {
		return Package{}, errors.New("private judge package is unavailable")
	}
	return b, nil
}

func (inv inventory) matches(side sideText) bool {
	actual := inventory{Files: []inventoryEntry{}}
	for _, file := range side.Source {
		if !sourcePath(file.Path) {
			return false
		}
		mapping, ok := inv.Lines[file.Path]
		if !ok || mapping.Lines != len(file.Lines) {
			return false
		}
		var text strings.Builder
		for i, line := range file.Lines {
			if line.Line != i+1 {
				return false
			}
			text.WriteString(line.Text)
		}
		actual.add("tree/"+file.Path, "source", []byte(text.String()))
	}
	if side.Manifest != nil {
		actual.addJSON("lmark.json", "manifest", side.Manifest)
	}
	original := side.Result
	original.Execution = slices.Clone(original.Execution)
	original.SoftFlags = slices.Clone(original.SoftFlags)
	if original.Side != side.Side {
		return false
	}
	original.Side = ""
	unqualify := func(id string) string { return strings.TrimPrefix(id, side.Side+"/") }
	for i := range original.Execution {
		id := original.Execution[i].ID
		if id != "" {
			local := unqualify(id)
			if id == local || inv.Observations[local] == "" {
				return false
			}
			original.Execution[i].ID = local
		}
	}
	for i := range original.SoftFlags {
		id := original.SoftFlags[i].ID
		local := unqualify(id)
		if id == local || inv.Observations[local] == "" {
			return false
		}
		original.SoftFlags[i].ID = local
	}
	actual.addJSON("result.json", "result", original)
	slices.SortFunc(actual.Files, func(a, b inventoryEntry) int { return strings.Compare(a.Path, b.Path) })
	return len(inv.Lines) == len(side.Source) && slices.Equal(inv.Files, actual.Files)
}

type Citation struct {
	Revision         string `json:"revision"`
	Archive          string `json:"archive"`
	Path             string `json:"sealed_path"`
	Digest           string `json:"sealed_file_sha256"`
	First            int    `json:"first_line"`
	Last             int    `json:"last_line"`
	Masked           []int  `json:"masked_lines,omitempty"`
	UnchangedStarter bool   `json:"unchanged_starter,omitempty"`
}

// Cite resolves an inclusive excerpt against the exact checked request and
// reports the matching location in the sealed archive privately.
func (p Packager) Cite(ctx context.Context, pin, recipient, order, side, path string, first, last int, excerpt *string) (Citation, error) {
	if side != "A" && side != "B" || !sourcePath(path) || first < 1 || last < first {
		return Citation{}, errors.New("invalid blinded citation")
	}
	_, orders, err := p.checkOrders(ctx, pin, recipient, "")
	if err != nil {
		return Citation{}, err
	}
	return orders[order].cite(side, path, first, last, excerpt)
}

func (o CheckedOrder) cite(side, path string, first, last int, excerpt *string) (Citation, error) {
	if side != "A" && side != "B" || !sourcePath(path) || first < 1 || last < first {
		return Citation{}, errors.New("invalid blinded citation")
	}
	i := int(side[0] - 'A')
	if i >= len(o.inventories) {
		return Citation{}, errors.New("checked side is unavailable")
	}
	inv := o.inventories[i]
	mapping, ok := inv.Lines[path]
	if !ok || last > mapping.Lines {
		return Citation{}, errors.New("citation does not resolve to checked source lines")
	}
	if excerpt != nil {
		// The inventory check already established exactly one file for the path.
		for _, file := range o.evidence[i].Source {
			if file.Path != path {
				continue
			}
			var text strings.Builder
			for _, line := range file.Lines[first-1 : last] {
				text.WriteString(line.Text)
			}
			if text.String() != *excerpt {
				return Citation{}, errors.New("citation excerpt differs from the checked lines")
			}
		}
	}
	return Citation{inv.Source.Revision, inv.Source.Source, mapping.Original, mapping.Digest,
		first, last, slices.DeleteFunc(slices.Clone(mapping.Masked), func(n int) bool { return n < first || n > last }), mapping.UnchangedStarter}, nil
}
