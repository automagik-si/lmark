package preview

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"automagik.si/lmark/internal/app"
)

type config = app.Config
type configCheck = app.ConfigCheck

var parseConfig = app.ParseConfig
var readConfig = app.ReadConfig

var idPart = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func runSystem(id string) (string, error) {
	parts := strings.Split(id, "/")
	if len(parts) == 3 && idPart.MatchString(parts[0]) && idPart.MatchString(parts[1]) {
		n, err := strconv.Atoi(parts[2])
		if err == nil && n > 0 && strconv.Itoa(n) == parts[2] {
			return parts[1], nil
		}
	}
	return "", errors.New("expected run id <task>/<system>/<n>")
}

var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

func privateAddress(value string) (netip.Addr, error) {
	a, err := netip.ParseAddr(value)
	if err == nil && a.Zone() == "" && (a.IsLoopback() || a.IsPrivate() || tailnetRange.Contains(a)) {
		return a, nil
	}
	return netip.Addr{}, fmt.Errorf("preview address %q must be a private, tailnet or loopback IP", value)
}

const previewArtifacts = "artifacts/preview"

func logPath(name string) string {
	return filepath.ToSlash(filepath.Join(previewArtifacts, name+".log"))
}
