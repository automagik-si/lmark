package judge

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/probe"
)

func reviewsGroup(id string) string {
	return "judge/reviews/" + strings.TrimPrefix(id, "sha256:")
}

func (r Runner) reviews(id string, m manifest) ([]adjudication, error) {
	out := append([]adjudication{}, m.Reviews...)
	group := reviewsGroup(id)
	entries, err := fs.ReadDir(r.Blind.Store.FS(), group)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".write-") {
			continue
		}
		var decision adjudication
		if err := readObject(r.Blind.Store, group, "sha256:"+entry.Name(), &decision); err != nil {
			return nil, err
		}
		out = append(out, decision)
	}
	return out, nil
}

// Review binds an operator's intent and attribution decision to sealed bytes.
// An innocent-quote decision can release a quarantined pair on the next run.
func (r Runner) Review(ctx context.Context, manifestID string, review Review) (string, error) {
	if !validReview(review) {
		return "", errors.New("invalid private grader review")
	}
	m, err := r.loadManifest(manifestID)
	if err != nil {
		return "", err
	}
	unlock, err := r.lock(ctx, manifestID)
	if err != nil {
		return "", err
	}
	defer unlock()
	for _, p := range m.Pairs {
		if p.Package != review.Package || p.Orders == nil {
			continue
		}
		checked, err := r.checkPair(ctx, review.Package)
		if err != nil {
			return "", err
		}
		decisions, err := r.reviews(manifestID, m)
		if err != nil {
			return "", err
		}
		decision, err := r.adjudicate(ctx, checked, p, review, decisions)
		if err != nil {
			return "", err
		}
		return r.Blind.Store.Put(reviewsGroup(manifestID), decision)
	}
	return "", errors.New("grader review must cite a checked package in the schedule")
}

func validReview(review Review) bool {
	return len(review.Source.Excerpt) > 0 && len(review.Source.Excerpt) <= 4096 && probe.IsDigest(review.Package) && (review.Source.Side == "A" || review.Source.Side == "B") && label(review.Reason) &&
		(review.Disposition == "confirmed_instruction" || review.Disposition == "innocent_quote")
}

func (r Runner) adjudicate(ctx context.Context, checked blind.CheckedPair, p frozenPair, review Review, prior []adjudication) (adjudication, error) {
	s := review.Source
	location, err := r.Blind.ReviewLocation(ctx, checked.Orders["AB"], s.Side, s.Path, s.First, s.Last, s.Excerpt)
	if err != nil {
		return adjudication{}, err
	}
	decision := adjudication{review, p.Runs[s.Side[0]-'A'], location}
	for _, old := range prior {
		if old.Run == decision.Run && old.Location.Path == location.Path && old.Location.Revision == location.Revision &&
			old.Disposition != decision.Disposition && old.Location.First <= location.Last && location.First <= old.Location.Last {
			return adjudication{}, errors.New("grader review conflicts with the existing decision on the same sealed lines")
		}
	}
	return decision, nil
}

func confirmedRun(p frozenPair, decisions []adjudication) string {
	for _, d := range decisions {
		if d.Disposition == "confirmed_instruction" && (d.Run == p.Runs[0] || d.Run == p.Runs[1]) {
			return d.Run
		}
	}
	return ""
}

func checkAllegations(a attempt, p frozenPair, decisions []adjudication) bool {
	if a.End == nil {
		return false
	}
	for _, c := range a.End.Checks {
		if c.Item != "" || c.Source == nil {
			continue
		}
		run := p.Runs[orderSide(a.Start.Order, c.Side)]
		resolved := false
		for _, d := range decisions {
			if d.Run == run && d.Location.Revision == c.Source.Revision && d.Location.Path == c.Source.Path &&
				d.Location.First <= c.Source.First && d.Location.Last >= c.Source.Last {
				resolved = true
				break
			}
		}
		if !resolved {
			return true
		}
	}
	return false
}
