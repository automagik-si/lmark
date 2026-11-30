package main

import (
	"flag"
	"os"
	"regexp"
	"strings"
	"testing"
)

// RFC-0058 D, lead ruling 7: every D run carries the slug below in --label. The parse is offline: no run is
// prepared. A label key must also match the key pattern of the measurements/1 record schema.
func TestDLabelSlugIsAccepted(t *testing.T) {
	want := map[string]string{
		"rfc0058_d": "a-failed-gate3_cleared-optest-fixture-v2",
		"series":    "0.2-D-prefill-chunk-1280-candidate",
		"d_arm":     "max_num_batched_tokens:1280",
	}
	schema, err := os.ReadFile("../../schemas/measurements-1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	const keyPattern = `^[a-z0-9_.-]+$`
	if !strings.Contains(string(schema), `"`+keyPattern+`"`) {
		t.Fatalf("the record schema no longer names the label key pattern %s", keyPattern)
	}
	for _, command := range []string{"prepare", "go"} {
		t.Run(command, func(t *testing.T) {
			var flags prepFlags
			fs := flag.NewFlagSet(command, flag.ContinueOnError)
			flags.bind(fs, command == "go")
			args := []string{"--task", "01-viewer", "--system", "omp-19.2.1_inkling-2-mini_nvfp4_think-high"}
			for _, key := range []string{"rfc0058_d", "series", "d_arm"} {
				args = append(args, "--label", key+"="+want[key])
			}
			if err := fs.Parse(args); err != nil {
				t.Fatal(err)
			}
			got := flags.options().Labels
			if len(got) != len(want) {
				t.Fatalf("labels = %v, want %v", got, want)
			}
			for key, value := range want {
				if got[key] != value {
					t.Errorf("label %s = %q, want %q", key, got[key], value)
				}
				if !regexp.MustCompile(keyPattern).MatchString(key) {
					t.Errorf("label key %q does not match the record schema", key)
				}
			}
		})
	}
}

func TestPrepareNewSessionFlag(t *testing.T) {
	for _, command := range []string{"prepare", "go"} {
		t.Run(command, func(t *testing.T) {
			for _, tc := range []struct {
				name string
				flag string
				want bool
			}{
				{name: "default", want: true},
				{name: "explicit opt-out", flag: "--new-session=false", want: false},
				{name: "explicit opt-in", flag: "--new-session", want: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					var flags prepFlags
					fs := flag.NewFlagSet(command, flag.ContinueOnError)
					flags.bind(fs, command == "go")
					args := []string{"--task", "00-smoke", "--system", "null"}
					if tc.flag != "" {
						args = append(args, tc.flag)
					}
					if err := fs.Parse(args); err != nil {
						t.Fatal(err)
					}
					if got := flags.options().NewSession; got != tc.want {
						t.Errorf("NewSession = %v, want %v", got, tc.want)
					}
				})
			}
		})
	}
}
