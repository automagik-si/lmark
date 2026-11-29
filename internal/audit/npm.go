package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// NPMExecution is a successful npm-descended shell exec whose argv and
// npm lifecycle environment identified the same command. The raw command
// and the remaining environment never enter the result.
type NPMExecution struct {
	Manifest  string `json:"manifest"`
	Event     string `json:"event"`
	ScriptSHA string `json:"script_sha256"`
	PID       int    `json:"pid"`
	At        string `json:"epoch"`
}

func NPMExecutions(base, entry string) []NPMExecution {
	var drops Drops
	tree, entryPID, entryTime := discover(base, Policy{Entry: entry}, &drops)
	var events []NPMExecution
	for _, p := range tree {
		readTrace(p.file, func(at, raw string) {
			name, args, result := parts(raw)
			if name != "execve" || result != "0" {
				return
			}
			chain, ok := attribution(tree, p, entryPID, entryTime, at)
			if !ok || !slices.ContainsFunc(chain, func(e atPath) bool { return e.path == "/opt/node/bin/npm" }) {
				return
			}
			if e, ok := parseNPMExecution(args); ok {
				e.PID, e.At = p.pid, at
				events = append(events, e)
			}
		})
	}
	slices.SortFunc(events, func(a, b NPMExecution) int {
		if order := strings.Compare(a.At, b.At); order != 0 {
			return order
		}
		return a.PID - b.PID
	})
	return events
}

func parseNPMExecution(args string) (NPMExecution, bool) {
	fields := cString.FindAllStringIndex(args, 4)
	if len(fields) != 4 || !strings.HasPrefix(args[fields[3][1]:], "], [") {
		return NPMExecution{}, false
	}
	decode := func(i int) (string, error) { return strconv.Unquote(args[fields[i][0]:fields[i][1]]) }
	executable, _ := decode(0)
	command, _ := decode(2)
	script, err := decode(3)
	if err != nil || command != "-c" || !slices.Contains([]string{"/bin/sh", "/usr/bin/sh", "/bin/bash", "/usr/bin/bash"}, executable) {
		return NPMExecution{}, false
	}
	var e NPMExecution
	var envScript string
	for _, field := range cString.FindAllString(args[fields[3][1]+4:], -1) {
		value, err := strconv.Unquote(field)
		if err != nil {
			continue
		}
		key, value, _ := strings.Cut(value, "=")
		switch key {
		case "npm_package_json":
			e.Manifest = value
		case "npm_lifecycle_event":
			e.Event = value
		case "npm_lifecycle_script":
			envScript = value
		}
	}
	if script == "" || envScript != script || !strings.HasPrefix(e.Manifest, "/work/") ||
		!slices.Contains([]string{"preinstall", "install", "postinstall"}, e.Event) {
		return NPMExecution{}, false
	}
	sum := sha256.Sum256([]byte(script))
	e.ScriptSHA = hex.EncodeToString(sum[:])
	return e, true
}
