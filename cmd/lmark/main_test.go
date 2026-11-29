package main

import (
	"flag"
	"testing"
)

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
