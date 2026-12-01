package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"time"

	"automagik.si/lmark/internal/serving"
)

const (
	modelsPreparePath = "artifacts/serving/models-prepare.json"
	modelsEndPath     = "artifacts/serving/models.json"
)

func captureModels(dir, path string) error {
	models, err := serving.Models(30 * time.Second)
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, path), models)
}

func readModelSnapshot(dir, path string) (map[string]any, error) {
	var snapshot map[string]any
	if err := readJSON(filepath.Join(dir, path), &snapshot); err != nil {
		return nil, err
	}
	cards, ok := snapshot["data"].([]any)
	if !ok || len(cards) == 0 {
		return nil, fmt.Errorf("%s has no model cards", path)
	}
	for i, card := range cards {
		model, _ := card.(map[string]any)
		if id, _ := model["id"].(string); id == "" {
			return nil, fmt.Errorf("%s has no id for model card %d", path, i)
		}
		// vLLM can stamp each response afresh. Keep the timestamp in the artifact.
		delete(model, "created")
		// vLLM can also regenerate permission IDs and timestamps on each read.
		permissions, _ := model["permission"].([]any)
		for _, value := range permissions {
			permission, _ := value.(map[string]any)
			delete(permission, "id")
			delete(permission, "created")
		}
	}
	return snapshot, nil
}

func readEndModels(dir string, prepare map[string]any) (map[string]any, string) {
	end, err := readModelSnapshot(dir, modelsEndPath)
	if err != nil {
		return nil, "GET /v1/models through the run relay did not produce a readable end snapshot"
	}
	if prepare != nil && !reflect.DeepEqual(prepare, end) {
		return end, "GET /v1/models through the run relay differed between prepare and end"
	}
	return end, ""
}

func captureEndModels(dir string) string {
	if err := captureModels(dir, modelsEndPath); err != nil {
		return fmt.Sprintf("GET /v1/models through the run relay failed at the end: %v", err)
	}
	prepare, err := readModelSnapshot(dir, modelsPreparePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Sprintf("could not read prepare model snapshot for end comparison: %v", err)
	}
	_, issue := readEndModels(dir, prepare)
	return issue
}

func recordServing(dir string, facts serving.Facts, endIssue string, miss *serving.Missing) (map[string]any, error) {
	models, err := readModelSnapshot(dir, modelsPreparePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("prepare model snapshot: %w", err)
	}
	if endIssue == "" {
		end, issue := readEndModels(dir, models)
		endIssue = issue
		if models == nil {
			models = end // runs prepared by older runners only have the end snapshot
		}
	}
	if endIssue != "" {
		miss.Add("serving.models_endpoint", endIssue)
	}
	block := serving.Block(facts, models, miss)
	serving.ApplySentSampling(block, filepath.Join(dir, RelayLogPath), miss)
	return block, nil
}
