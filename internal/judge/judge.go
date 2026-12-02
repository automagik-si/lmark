// Package judge evaluates a completed run by launching another agent harness as the judge
// (zero direct LLM SDK or API key plumbing) and validates judge.json against a JSON Schema.
package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"automagik.si/lmark/internal/harness"
	"automagik.si/lmark/internal/hud"
	"automagik.si/lmark/internal/runstore"
	"automagik.si/lmark/internal/tasks"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type Request struct {
	RunID        string
	JudgeHarness string
	JudgeModel   string
	Effort       string
	Yolo         bool
	CustomCmd    string
	DisableHUD   bool
}

const judgeSchemaJSON = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["overall", "summary", "criteria"],
  "properties": {
    "overall": { "type": "number", "minimum": 0, "maximum": 100 },
    "summary": { "type": "string", "minLength": 1 },
    "strengths": { "type": "array", "items": { "type": "string" } },
    "issues": { "type": "array", "items": { "type": "string" } },
    "criteria": {
      "type": "array",
      "minItems": 1,
      "items": {
        "type": "object",
        "required": ["id", "score", "notes"],
        "properties": {
          "id": { "type": "string", "minLength": 1 },
          "score": { "type": "number", "minimum": 0, "maximum": 10 },
          "weight": { "type": "number", "minimum": 0 },
          "notes": { "type": "string", "minLength": 1 },
          "evidence": { "type": "array", "items": { "type": "string" } }
        }
      }
    }
  }
}`

// Run creates JUDGE_PROMPT.md in the run directory, launches the chosen judge agent harness
// attached to the user's terminal, and validates the resulting judge.json.
func Run(ctx context.Context, store *runstore.Store, req Request) (runstore.JudgeReport, error) {
	bundle, err := store.Load(req.RunID)
	if err != nil {
		return runstore.JudgeReport{}, err
	}
	task, _ := tasks.Load(bundle.Meta.Task)
	rubric := task.Rubric
	if strings.TrimSpace(rubric) == "" {
		rubric = "Score correctness, architecture, UX/visuals, and tests from 0 to 10 with file:line evidence."
	}

	outPath := filepath.Join(bundle.Dir, "judge.json")
	prompt := buildJudgePrompt(bundle, rubric, outPath)
	promptFile := filepath.Join(bundle.Dir, "JUDGE_PROMPT.md")
	if err := os.WriteFile(promptFile, []byte(prompt), 0o644); err != nil {
		return runstore.JudgeReport{}, err
	}

	argv, err := harness.BuildCommand(harness.LaunchOpts{
		Harness:    req.JudgeHarness,
		Model:      req.JudgeModel,
		Effort:     req.Effort,
		Yolo:       req.Yolo,
		Prompt:     prompt,
		PromptFile: promptFile,
		CustomCmd:  req.CustomCmd,
	})
	if err != nil {
		return runstore.JudgeReport{}, err
	}

	if req.JudgeHarness == "manual" {
		fmt.Printf("\nJudge prompt ready: %s\n", promptFile)
		fmt.Printf("Write validated JSON to: %s\n", outPath)
		return runstore.JudgeReport{}, fmt.Errorf("manual judge: write %s and re-run validation", outPath)
	}

	_, err = hud.Run(ctx, argv, hud.Options{
		WorkDir:    bundle.Dir,
		Task:       "judge:" + bundle.Meta.Task,
		User:       bundle.Meta.User,
		Harness:    req.JudgeHarness,
		Model:      req.JudgeModel,
		Effort:     req.Effort,
		RunID:      bundle.Meta.ID,
		DisableHUD: req.DisableHUD,
		Env: []string{
			"LMARK_JUDGE_OUTPUT=" + outPath,
			"LMARK_PROMPT_FILE=" + promptFile,
			"LMARK_PROMPT=" + prompt,
		},
	})
	if err != nil {
		return runstore.JudgeReport{}, err
	}

	return LoadAndValidate(bundle, outPath, req.JudgeHarness, req.JudgeModel, store)
}

// LoadAndValidate validates judge.json against the JSON Schema and stamps judge metadata.
func LoadAndValidate(bundle runstore.RunBundle, path, judgeHarness, judgeModel string, store *runstore.Store) (runstore.JudgeReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return runstore.JudgeReport{}, fmt.Errorf("judge did not produce %s: %w", path, err)
	}
	if err := ValidateBytes(raw); err != nil {
		return runstore.JudgeReport{}, fmt.Errorf("invalid judge.json: %w", err)
	}
	var rep runstore.JudgeReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return runstore.JudgeReport{}, err
	}
	rep.RunID = bundle.Meta.ID
	if rep.JudgeHarness == "" {
		rep.JudgeHarness = judgeHarness
	}
	if rep.JudgeModel == "" {
		rep.JudgeModel = judgeModel
		if rep.JudgeModel == "" {
			rep.JudgeModel = "default"
		}
	}
	rep.JudgedAt = time.Now().UTC()
	if store != nil {
		_ = store.SaveJudge(bundle.Dir, rep)
	}
	return rep, nil
}

func ValidateBytes(raw []byte) error {
	c := jsonschema.NewCompiler()
	schemaDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(judgeSchemaJSON))
	if err != nil {
		return err
	}
	if err := c.AddResource("judge.schema.json", schemaDoc); err != nil {
		return err
	}
	sch, err := c.Compile("judge.schema.json")
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return sch.Validate(inst)
}

func buildJudgePrompt(b runstore.RunBundle, rubric, outPath string) string {
	var sb strings.Builder
	sb.WriteString("# lmark Independent Code & Output Judge\n\n")
	sb.WriteString("You are acting as an **independent, strict evaluator** for an `lmark` benchmark submission.\n")
	sb.WriteString("Do NOT modify any code inside `workspace/`. Inspect the workspace, automated evaluation report, and screenshots/video, then write your verdict as valid JSON to `")
	sb.WriteString(outPath)
	sb.WriteString("`.\n\n")
	sb.WriteString("## Files to Inspect\n")
	sb.WriteString("- Workspace source code: `./workspace/`\n")
	sb.WriteString("- Task prompt: `./workspace/PROMPT.md`\n")
	sb.WriteString("- Objective eval report: `./eval.json`\n")
	sb.WriteString("- Screenshots: `./screenshots/`\n")
	if b.Eval != nil && b.Eval.VideoFile != "" {
		sb.WriteString("- Showcase video: `./" + b.Eval.VideoFile + "`\n")
	}
	sb.WriteString("\n## Rubric\n\n")
	sb.WriteString(rubric)
	sb.WriteString("\n\n## Required Output (`" + outPath + "`)\n")
	sb.WriteString("Write ONLY valid JSON matching this structure:\n```json\n")
	sb.WriteString(`{
  "overall": 82.5,
  "summary": "Concise overall assessment grounded in observed code and output.",
  "strengths": ["Concrete strength with file:line"],
  "issues": ["Concrete gap or bug with file:line"],
  "criteria": [
    {
      "id": "visual_fidelity",
      "score": 8.5,
      "weight": 3,
      "notes": "Evidence-backed justification.",
      "evidence": ["src/renderer.ts:42"]
    }
  ]
}
`)
	sb.WriteString("```\n")
	return sb.String()
}
