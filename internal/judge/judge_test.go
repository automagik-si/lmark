package judge

import "testing"

func TestValidateBytes(t *testing.T) {
	valid := []byte(`{
		"overall": 86.5,
		"summary": "Clean WebGPU engine with solid storm progression.",
		"strengths": ["Procedural ocean shader src/ocean.wgsl:14"],
		"issues": ["Rain streaks sparse at level 4"],
		"criteria": [
			{"id": "visual_fidelity", "score": 8.5, "weight": 3, "notes": "Rich dusk lighting", "evidence": ["src/sky.wgsl:22"]}
		]
	}`)
	if err := ValidateBytes(valid); err != nil {
		t.Fatalf("expected valid judge.json, got %v", err)
	}

	invalid := []byte(`{"overall": 150, "summary": "", "criteria": []}`)
	if err := ValidateBytes(invalid); err == nil {
		t.Fatalf("expected validation failure for out-of-range overall and empty criteria")
	}
}
