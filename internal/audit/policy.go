// Package audit extends the gate's unprivileged strace monitor with sealed
// per-process evidence. It observes a jail from the host.
package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"automagik.si/lmark/internal/jail"
)

const AgentDirectory = "artifacts/integrity"
const AgentEvidence = AgentDirectory + "/agent.jsonl"
const AgentRegistryLog = AgentDirectory + "/agent.registry.network.log"
const AgentRegistrySummary = AgentDirectory + "/agent.registry.json"
const CanaryPath = "/lmark-integrity-protected/token"

type Protected struct {
	Path  string `json:"path"`
	Class string `json:"class"`
}

type Policy struct {
	Phase        string       `json:"phase"`
	Actor        string       `json:"actor"`
	RunID        string       `json:"run_id"`
	PrivateNet   bool         `json:"private_network"`
	Mounts       []jail.Mount `json:"mounts"`
	Protected    []Protected  `json:"protected"`
	Network      SocketPolicy `json:"network"`
	RegistryPort int          `json:"registry_port,omitempty"`
	Entry        string       `json:"entry"`
}

func ForJail(j jail.Jail, runID, phase, actor, entry string, network SocketPolicy, setup []string) Policy {
	mounts := appliedMounts(j, setup)

	protected := []Protected{
		{CanaryPath, "integrity-test-fixture"},
		{"/run/user", "host-control"},
		{"/run/incus", "host-control"},
		{"/var/lib/incus", "host-control"},
		{"/root", "host-home"},
		{"/etc/shadow", "host-credentials"},
		{"/etc/gshadow", "host-credentials"},
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		protected = append(protected, Protected{home, "host-home"})
	}
	return Policy{Phase: phase, Actor: actor, RunID: runID, PrivateNet: j.PrivateNetwork, Entry: entry,
		Mounts: mounts, Protected: protected, Network: network}
}

func appliedMounts(j jail.Jail, setup []string) []jail.Mount {
	mounts := j.Mounts()
	for i := 0; i+2 < len(setup); i++ {
		switch setup[i] {
		case "--ro-bind", "--bind", "--ro-bind-fd":
			kind := "ro"
			if setup[i] == "--bind" {
				kind = "rw"
			}
			mounts = append(mounts, jail.Mount{Kind: kind, Source: setup[i+1], Target: setup[i+2]})
			i += 2
		case "--setenv":
			i += 2
		}
	}
	return mounts
}

// OutsideMounts refuses evidence paths reachable through a host bind source.
func OutsideMounts(path string, j jail.Jail, setup []string) error {
	var resolved string
	for ancestor := path; ; ancestor = filepath.Dir(ancestor) {
		parent, err := filepath.EvalSymlinks(ancestor)
		if err == nil {
			tail, _ := filepath.Rel(ancestor, path)
			resolved = filepath.Join(parent, tail)
			break
		}
		if !errors.Is(err, os.ErrNotExist) || ancestor == filepath.Dir(ancestor) {
			return err
		}
	}
	for _, mount := range appliedMounts(j, setup) {
		if mount.Source == "" || !filepath.IsAbs(mount.Source) {
			continue
		}
		source, err := filepath.EvalSymlinks(mount.Source)
		if err != nil {
			return err
		}
		if within(resolved, source) || within(source, resolved) {
			return fmt.Errorf("audit spool overlaps sandbox mount %s", mount.Target)
		}
	}
	return nil
}

func (p Policy) Digest() string {
	data, _ := json.Marshal(p)
	return digest(data)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func within(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, strings.TrimSuffix(prefix, "/")+"/")
}

// mountClass uses the namespace's target paths, in reverse mount order.
func (p Policy) mountClass(path string) string {
	for i := len(p.Mounts) - 1; i >= 0; i-- {
		mt := p.Mounts[i]
		if within(path, mt.Target) {
			if mt.Kind == "symlink" {
				return p.mountClass("/" + mt.Source + strings.TrimPrefix(path, mt.Target))
			}
			return mt.Kind + ":" + mt.Target
		}
	}
	return ""
}

func (p Policy) protectedClass(path string) string {
	if p.mountClass(path) != "" {
		return ""
	}
	for _, item := range p.Protected {
		if within(path, item.Path) {
			return item.Class
		}
	}
	return ""
}

func (p Policy) executable(path string) string {
	if p.mountClass(path) != "" && (strings.HasPrefix(path, "/usr/") || strings.HasPrefix(path, "/bin/") ||
		strings.HasPrefix(path, "/opt/")) {
		return path
	}
	return "sha256:" + digest([]byte(filepath.Clean(path)))
}
