// Package verdict reads and links the evidence shared by the offline verdict commands.
package verdict

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const RunIDPattern = `^[A-Za-z0-9_+-][A-Za-z0-9_.+-]*/[A-Za-z0-9_+-][A-Za-z0-9_.+-]*/[1-9][0-9]*$`

var runID = regexp.MustCompile(RunIDPattern)

// RunNumber validates the store-relative ID before it can be used as a path.
func RunNumber(id string) (int64, error) {
	if !runID.MatchString(id) {
		return 0, fmt.Errorf("invalid run ID %q (want task/system/number)", id)
	}
	return strconv.ParseInt(id[strings.LastIndex(id, "/")+1:], 10, 64)
}

func ReadPlan[T any](path string, schema []byte) (T, error) {
	var plan T
	data, err := os.ReadFile(path)
	if err != nil {
		return plan, err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return plan, fmt.Errorf("%s: %w", path, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return plan, fmt.Errorf("embedded plan schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("plan.json", doc); err != nil {
		return plan, err
	}
	s, err := c.Compile("plan.json")
	if err != nil {
		return plan, err
	}
	if err := s.Validate(value); err != nil {
		return plan, fmt.Errorf("%s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return plan, dec.Decode(&plan)
}

// Write stores a verdict beside the input using an atomic rename.
func Write(planPath string, value any) (string, error) {
	path := strings.TrimSuffix(planPath, filepath.Ext(planPath)) + ".verdict.json"
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".lmark-verdict-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return path, os.Rename(f.Name(), path)
}

const (
	Pass       = "pass"
	Fail       = "fail"
	Unverified = "unverified"
)

type Guard struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

func Check(name string, ok bool, reason string) Guard {
	if ok {
		return Guard{Name: name, Status: Pass}
	}
	return Guard{Name: name, Status: Fail, Reason: reason}
}

func Unknown(name, reason string) Guard {
	return Guard{Name: name, Status: Unverified, Reason: reason}
}
