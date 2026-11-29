package probe

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"automagik.si/lmark/internal/taskmanifest"
)

type runReference struct {
	System      string              `json:"system"`
	Lmark       int                 `json:"lmark"`
	Interval    []float64           `json:"interval95"`
	Layers      map[string]*float64 `json:"by_layer"`
	Provisional bool                `json:"provisional"`
	Reasons     []string            `json:"provisional_reasons"`
}
type groupReference struct {
	N      int      `json:"n"`
	Passed int      `json:"passed"`
	Runs   []string `json:"runs"`
	Score  struct {
		Mean     float64   `json:"mean"`
		Best     float64   `json:"best"`
		Interval []float64 `json:"ci95"`
	} `json:"score"`
	Cost   *float64 `json:"cost_usd"`
	Time   *float64 `json:"wall_s"`
	Tokens *float64 `json:"output_tokens"`
}
type overallReference struct {
	Score    *float64  `json:"score"`
	Interval []float64 `json:"ci95"`
	Missing  []string  `json:"tasks_missing"`
}
type ratingReference struct {
	Rating   float64   `json:"rating"`
	Interval []float64 `json:"ci95"`
	Ranks    []int     `json:"rank_range"`
}
type taskReference struct {
	Runs        int     `json:"runs"`
	FailureRate float64 `json:"failure_rate"`
}
type fixtureRun struct {
	ID     string `json:"run"`
	Task   string `json:"task"`
	System struct {
		ID      string `json:"id"`
		Name    string `json:"display_name"`
		Harness string `json:"harness"`
	} `json:"system"`
	Gate struct {
		Passed bool   `json:"passed"`
		Check  string `json:"failed_check"`
		Reason string `json:"reason"`
	} `json:"gate"`
	Times struct {
		Wall  float64  `json:"wall_s"`
		First *float64 `json:"first_working_s"`
	} `json:"times"`
	Usage struct {
		Turns       int            `json:"turns"`
		Compactions int            `json:"compactions"`
		Fallback    int            `json:"fallback_turns"`
		Cost        float64        `json:"cost_usd"`
		Energy      *float64       `json:"energy_kwh"`
		Tokens      map[string]int `json:"tokens"`
	} `json:"usage"`
	Artifacts struct {
		Video *struct {
			Path string `json:"path"`
		} `json:"video"`
		Frames []struct {
			Path string `json:"path"`
		} `json:"timelapse"`
		Replay string `json:"session_replay"`
	} `json:"artifacts"`
	Media map[string]string `json:"-"`
}
type fixtureTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Arena struct {
		Minimum int `json:"min_view_ms"`
	} `json:"arena"`
}
type fixtureData struct {
	Runs      map[string]fixtureRun
	Tasks     map[string]fixtureTask
	Names     map[string]string
	Pair      map[string][]string
	Labels    []string
	Reference struct {
		Runs        map[string]runReference              `json:"runs"`
		Systems     map[string]map[string]groupReference `json:"systems"`
		Tasks       map[string]taskReference             `json:"tasks"`
		Overall     map[string]overallReference          `json:"overall"`
		Leaderboard map[string][]string                  `json:"leaderboard"`
		Arena       struct {
			Systems map[string]struct {
				Order   []string                   `json:"order"`
				Ratings map[string]ratingReference `json:"systems"`
			} `json:"system_level"`
		} `json:"arena"`
		Pareto struct {
			Systems map[string]map[string][]string `json:"systems"`
		} `json:"pareto"`
	}
}
type navigationInputs struct {
	Sets map[string]*fixtureData
	Keys map[string]map[string]navigationCase
	Axe  string
}
type navigationCase struct {
	Surface, Task, System, Run, Axis, Flow string
}

var axes = []string{"cost_usd", "wall_s", "output_tokens"}

func readFixtureData(root string, reference []byte) (*fixtureData, error) {
	d := &fixtureData{Runs: map[string]fixtureRun{}, Tasks: map[string]fixtureTask{}, Names: map[string]string{}, Pair: map[string][]string{}}
	if err := json.Unmarshal(reference, &d.Reference); err != nil {
		return nil, err
	}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		isRun := strings.HasPrefix(rel, "results/") && entry.Name() == "result.json"
		isTask := strings.HasPrefix(rel, "tasks/") && strings.HasSuffix(rel, ".json")
		if !isRun && !isTask {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if isRun {
			var r fixtureRun
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			if r.ID == "" || r.System.ID == "" {
				return errors.New("fixture run identity missing")
			}
			r.Media = map[string]string{}
			assets := []string{r.Artifacts.Replay}
			if r.Artifacts.Video != nil {
				assets = append(assets, r.Artifacts.Video.Path)
			}
			for _, frame := range r.Artifacts.Frames {
				assets = append(assets, frame.Path)
			}
			for _, asset := range assets {
				if asset == "" {
					continue
				}
				if !filepath.IsLocal(asset) {
					return errors.New("fixture media path is not local")
				}
				sha, _, err := taskmanifest.SHA256File(filepath.Join(filepath.Dir(path), asset))
				if err != nil {
					return err
				}
				r.Media[asset] = "sha256:" + sha
			}
			d.Runs[r.ID], d.Names[r.System.ID] = r, r.System.Name
		} else {
			var t fixtureTask
			if err := json.Unmarshal(raw, &t); err != nil {
				return err
			}
			if t.ID != "" {
				d.Tasks[t.ID] = t
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(d.Tasks) != 2 || len(d.Runs) != len(d.Reference.Runs) || len(d.Runs) == 0 {
		return nil, errors.New("fixture reference is missing navigation coverage")
	}
	for id, r := range d.Runs {
		if _, ok := d.Reference.Runs[id]; !ok {
			return nil, errors.New("fixture missing from reference")
		}
		if r.Gate.Passed && r.Artifacts.Video != nil {
			d.Pair[r.Task] = append(d.Pair[r.Task], id)
		}
	}
	for id, t := range d.Tasks {
		pair := d.Pair[id]
		slices.Sort(pair)
		if len(pair) < 2 || t.Arena.Minimum <= 0 || len(d.Reference.Systems[id]) == 0 ||
			len(d.Reference.Arena.Systems[id].Order) == 0 {
			return nil, errors.New("fixture task is missing a required navigation stratum")
		}
		for _, axis := range axes {
			if len(d.Reference.Pareto.Systems[id][axis]) == 0 {
				return nil, errors.New("fixture task is missing frontier points")
			}
		}
		d.Pair[id] = pair[:2]
	}
	for _, s := range d.Names {
		d.Labels = append(d.Labels, s)
	}
	return d, nil
}

func (s *Store) navigationInputs(o Options, pins *Pins) (*navigationInputs, error) {
	inputs := &navigationInputs{Sets: map[string]*fixtureData{}, Keys: map[string]map[string]navigationCase{}}
	if raw, err := s.ReadFile(axeAsset); err == nil && Digest(raw) == axeDigest {
		if _, err := s.PutBytes("measurement-assets", raw); err != nil {
			return nil, err
		}
		inputs.Axe = string(raw)
	}
	for set, path := range map[string]string{"public": filepath.Join(o.Repo, "tasks/01-viewer/starter/fixtures"), "hidden": o.Hidden} {
		ref := "starter.json"
		if set == "hidden" {
			ref = "hidden.json"
		}
		raw, err := s.ReadFile(objectPath("references", pins.Reference[ref]))
		if err != nil {
			return nil, err
		}
		d, err := readFixtureData(path, raw)
		if err != nil {
			return nil, errors.New("required navigation cases could not be reconstructed from the fixture pin")
		}
		inputs.Sets[set] = d
	}
	pins.Navigation = navigationVersion
	pins.Coverage = map[string]map[string][]string{}
	for set, d := range inputs.Sets {
		lookup := map[string]navigationCase{}
		pins.Coverage[set] = map[string][]string{}
		add := func(id string, c navigationCase) {
			key := Digest([]byte(strings.Join([]string{id, c.Surface, c.Task, c.System, c.Run, c.Axis, c.Flow}, "\x00")))
			pins.Coverage[set][id] = append(pins.Coverage[set][id], key)
			lookup[key] = c
		}
		for id, r := range d.Runs {
			add("viewer.data", navigationCase{Surface: "run", Task: r.Task, Run: id})
		}
		for task := range d.Tasks {
			add("viewer.bt", navigationCase{Surface: "arena", Task: task})
			for _, axis := range axes {
				add("viewer.pareto", navigationCase{Surface: "charts", Task: task, Axis: axis})
			}
			for system := range d.Reference.Systems[task] {
				add("viewer.distribution", navigationCase{Surface: "leaderboard", Task: task, System: system})
			}
			for _, flow := range []string{"compare", "arena"} {
				add("viewer.keyboard", navigationCase{Surface: flow, Task: task, Flow: flow})
			}
		}
		add("viewer.keyboard", navigationCase{Surface: "leaderboard", Flow: "leaderboard"})
		tasks := make([]string, 0, len(d.Tasks))
		for task := range d.Tasks {
			tasks = append(tasks, task)
		}
		slices.Sort(tasks)
		for _, id := range []string{"viewer.offline", "viewer.layout", "viewer.contrast"} {
			for _, surface := range surfaces {
				if surface == "run" || surface == "tasks" || surface == "arena" || surface == "compare" {
					for _, task := range tasks {
						add(id, navigationCase{Surface: surface, Task: task, Run: d.Pair[task][0]})
					}
				} else {
					add(id, navigationCase{Surface: surface})
				}
			}
		}
		for _, keys := range pins.Coverage[set] {
			slices.Sort(keys)
		}
		inputs.Keys[set] = lookup
	}
	return inputs, nil
}
