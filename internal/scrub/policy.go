// Package scrub builds and checks private publication derivatives.
package scrub

import (
	"crypto/sha256"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const scannerVersion = "scrub/1"
const policyVersion = "publication-privacy/1"

const (
	infrastructure = "private-infrastructure"
	identity       = "private-identity"
	credential     = "credential"
	clearance      = "media-or-clearance"
)

type Dictionary struct {
	Infrastructure []string `json:"infrastructure"`
	Identity       []string `json:"identity"`
	Restricted     []string `json:"restricted"`
}

// LocalDictionary derives the match terms without exposing Git or host output.
func LocalDictionary(repo, runs, verifier string, aliases map[string][]string) Dictionary {
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	shortHost, _, _ := strings.Cut(host, ".")
	d := Dictionary{Infrastructure: []string{home, host, shortHost, repo, runs, verifier}}
	if addresses, err := net.InterfaceAddrs(); err == nil {
		for _, entry := range addresses {
			if address, err := netip.ParsePrefix(entry.String()); err == nil {
				d.Infrastructure = append(d.Infrastructure, address.Addr().String())
			}
		}
	}
	if hosts, err := os.ReadFile("/etc/hosts"); err == nil {
		for line := range strings.SplitSeq(string(hosts), "\n") {
			beforeComment, _, _ := strings.Cut(line, "#")
			fields := strings.Fields(beforeComment)
			if len(fields) >= 2 && (slices.Contains(fields[1:], host) || slices.Contains(fields[1:], shortHost)) {
				d.Infrastructure = append(d.Infrastructure, fields...)
			}
		}
	}
	for _, names := range aliases {
		d.Infrastructure = append(d.Infrastructure, names...)
	}
	for _, key := range []string{"user.name", "user.email", "author.name", "author.email", "committer.name", "committer.email"} {
		out, _ := exec.Command("git", "-C", repo, "config", "--get", key).Output()
		d.Identity = append(d.Identity, string(out))
	}
	for _, variable := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		d.Identity = append(d.Identity, os.Getenv(variable))
	}
	// The configured project origin supplies a company term even on hosts using
	// an alias or custom local Git identity. Operators can add other spellings.
	out, _ := exec.Command("git", "-C", repo, "config", "--get", "remote.origin.url").Output()
	origin := strings.TrimSpace(string(out))
	if _, rest, ok := strings.Cut(origin, "://"); ok {
		origin = rest
	}
	if _, rest, ok := strings.Cut(origin, "@"); ok {
		origin = rest
	}
	_, ownerRepo, _ := strings.Cut(origin, "/")
	if colon := strings.IndexByte(origin, ':'); colon >= 0 && colon < strings.IndexByte(origin, '/') {
		ownerRepo = origin[colon+1:]
	}
	owner, _, ok := strings.Cut(ownerRepo, "/")
	if ok {
		if brand, _, _ := strings.Cut(owner, "-"); brand != "" {
			d.Identity = append(d.Identity, brand)
		}
	}
	return d.normalized()
}

type matchRule struct {
	class, id, reason string
}

var (
	loopbackAlias  = regexp.MustCompile(`(?i)\b(?:localhost(?:\.localdomain)?|127\.[0-9]{1,6}(?:\.[0-9]{1,3})?)\b`)
	mockHomes      = regexp.MustCompile(`/home/seg[1-9][0-9]*(?:/seg[1-9][0-9]*)*($|[[:space:]"'<>,;)\x60])`)
	homePaths      = regexp.MustCompile(`(?i)(?:/(?:home|Users)/[^\s/"'<>]+|/root(?:[/\s"'<>]|$)|[a-z]:[\\/]Users[\\/][^\s\\/"'<>]+|(?:^|[[:space:]"'=])~[/\\])`)
	terminalIDs    = regexp.MustCompile(`(?:\b(?:t[0-9][a-z0-9]{1,5}|p-[a-z0-9]{6,})\b|(?:^|[[:space:]"'])%[0-9]{1,9}\b)`)
	addresses      = regexp.MustCompile(`[[:xdigit:]:]*:[0-9]{1,3}(?:\.[0-9]{1,3}){3}|[0-9]{1,3}(?:\.[0-9]{1,3}){3}|[[:xdigit:]:]*:[[:xdigit:]:]+`)
	tailnet        = netip.MustParsePrefix("100.64.0.0/10")
	assignments    = regexp.MustCompile(`(?i)\b(?:[a-z0-9_-]*(?:api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|secret|password|passphrase|client[_-]?secret|private[_-]?key)|[a-z0-9_-]+_TOKEN|token|authorization|proxy-authorization|set-cookie|cookie)\s*["']?\s*[:=]\s*["']?([^\s"'\x60,;{}<>]+)`)
	providerTokens = regexp.MustCompile(`\b(?:sk-(?:ant-|proj-)?[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|xox[baprs]-[A-Za-z0-9-]{12,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[A-Za-z0-9_-]{30,}|eyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]{8,})\b`)
	privateKeys    = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	entropyTokens  = regexp.MustCompile(`[A-Za-z0-9_+=/-]{32,}`)
	hexToken       = regexp.MustCompile(`^[[:xdigit:]]+$`)
	uuidToken      = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[1-8][a-fA-F0-9]{3}-[89aAbB][a-fA-F0-9]{3}-[a-fA-F0-9]{12}$`)
	safeCredential = regexp.MustCompile(`(?i)^(?:\[?redacted\]?|null|false|true|none|placeholder|omitted|mock|undefined)$`)
	digestRE       = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
)

func digest(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

func anyTerm(lower string, terms []string) bool {
	for _, term := range terms {
		term = strings.ToLower(strings.TrimSpace(term))
		if term != "" && strings.Contains(lower, term) {
			return true
		}
	}
	return false
}

func privateAddress(text string) bool {
	for _, part := range addresses.FindAllStringIndex(text, -1) {
		value := text[part[0]:part[1]]
		ip, err := netip.ParseAddr(value)
		if err != nil {
			ip, err = netip.ParseAddr(strings.TrimPrefix(value, ":"))
		}
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified() || tailnet.Contains(ip) {
			return true
		}
	}
	return false
}

func secretAssignment(text string) bool {
	for _, match := range assignments.FindAllStringSubmatch(text, -1) {
		if !safeCredential.MatchString(match[1]) && !strings.HasPrefix(match[1], "[redacted") {
			return true
		}
	}
	return false
}

func highEntropy(text string) bool {
	for _, token := range entropyTokens.FindAllString(text, -1) {
		if uuidToken.MatchString(token) {
			continue
		}
		threshold := 4.3
		if hexToken.MatchString(token) {
			threshold = 3.4
		} else if !strings.ContainsAny(token, "0123456789+/=") {
			continue
		}
		var counts [128]int
		for i := range len(token) {
			counts[token[i]]++
		}
		entropy := 0.0
		for _, count := range counts {
			if count > 0 {
				p := float64(count) / float64(len(token))
				entropy -= p * math.Log2(p)
			}
		}
		if entropy >= threshold {
			return true
		}
	}
	return false
}

func (d Dictionary) match(text string, mockPaths bool, emit func(matchRule)) {
	lower := strings.ToLower(text)
	pathText := text
	if mockPaths {
		pathText = mockHomes.ReplaceAllString(pathText, "$1")
	}
	for _, rule := range []struct {
		matchRule
		matched bool
	}{
		{matchRule{infrastructure, "local-path-or-host", "private path or infrastructure literal"}, homePaths.MatchString(pathText) || anyTerm(lower, d.Infrastructure)},
		{matchRule{infrastructure, "local-address", "private, local or tailnet address"}, privateAddress(text) || loopbackAlias.MatchString(text)},
		{matchRule{infrastructure, "terminal-id", "terminal or pane identifier"}, terminalIDs.MatchString(lower)},
		{matchRule{identity, "local-identity", "private personal or company identity"}, anyTerm(lower, d.Identity)},
		{matchRule{credential, "credential-assignment", "credential-shaped assignment or header"}, secretAssignment(text)},
		{matchRule{credential, "credential-format", "provider token or private key shape"}, providerTokens.MatchString(text) || privateKeys.MatchString(text)},
		{matchRule{credential, "credential-entropy", "high-entropy credential-shaped value"}, highEntropy(text)},
		{matchRule{clearance, "restricted-literal", "fixture or brand literal restricted by local policy"}, anyTerm(lower, d.Restricted)},
	} {
		if rule.matched {
			emit(rule.matchRule)
		}
	}
}

func (d Dictionary) normalized() Dictionary {
	normalize := func(values []string) []string {
		out := make([]string, 0, len(values))
		for _, v := range values {
			if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
				out = append(out, v)
			}
		}
		sort.Strings(out)
		return slices.Compact(out)
	}
	return Dictionary{normalize(d.Infrastructure), normalize(d.Identity), normalize(d.Restricted)}
}
