package gate

import (
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const registryHost = "registry.npmjs.org"
const registrySocket = "/gate-registry.sock"
const proxyPort = 18200

// npm package metadata (including scoped packages) and canonical tarball paths.
var npmPath = regexp.MustCompile(`^/(?:@[a-z0-9_.~-]+/)?[a-z0-9_.~-]+(?:/-/[a-z0-9_.~+-]+\.tgz|/[a-zA-Z0-9_.~+-]+)?$`)

func registryPath(p string) bool {
	if !npmPath.MatchString(p) {
		return false
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func registryURL(u *url.URL) bool {
	return u.Scheme == "https" && u.Host == registryHost && u.User == nil &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && registryPath(u.Path)
}

type registry struct {
	server          *http.Server
	client          *http.Client
	log             *os.File
	mu              sync.Mutex
	allowed, denied int
	logErr          error
	closing         bool
	handlers        sync.WaitGroup
	tarballs        map[string]map[string]bool
	evidence        *registryEvidence
}

func serveRegistry(l net.Listener, log *os.File) *registry {
	return serveRegistryWith(l, log, nil, nil)
}

func serveRegistryWith(l net.Listener, log *os.File, evidence *registryEvidence, transport http.RoundTripper) *registry {
	r := &registry{log: log, evidence: evidence, tarballs: map[string]map[string]bool{}}
	if transport == nil {
		transport = &http.Transport{DialContext: (&net.Dialer{Timeout: 15 * time.Second}).DialContext, DisableCompression: evidence != nil}
	}
	r.client = &http.Client{
		Transport: transport,
		Timeout:   2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if r.evidence != nil {
				return r.observeRedirect(req, via)
			}
			if len(via) >= 5 || !registryURL(req.URL) || (req.Method != "GET" && req.Method != "HEAD") {
				r.record("redirect", false)
				return errors.New("registry redirect denied")
			}
			r.record("redirect", true)
			return nil
		},
	}
	r.server = &http.Server{Handler: r, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute}
	go r.server.Serve(l)
	return r
}

func (r *registry) record(kind string, allowed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	disposition := "denied"
	if allowed {
		disposition = "allowed"
		r.allowed++
	} else {
		r.denied++
	}
	_, err := fmt.Fprintf(r.log, "install registry %s %s\n", kind, disposition)
	r.logErr = errors.Join(r.logErr, err)
}

func (r *registry) close() (networkSummary, map[string]map[string]bool, error) {
	stopErr := r.stopAccepting()
	r.client.CloseIdleConnections()
	var evidenceErr error
	if r.evidence != nil {
		evidenceErr = r.evidence.close()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return networkSummary{Allowed: r.allowed, Denied: r.denied}, r.tarballs, errors.Join(stopErr, r.logErr, r.log.Close(), evidenceErr)
}

func (r *registry) stopAccepting() error {
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return nil
	}
	r.closing = true
	r.mu.Unlock()
	err := r.server.Close()
	r.handlers.Wait()
	return err
}

func (r *registry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return
	}
	r.handlers.Add(1)
	r.mu.Unlock()
	defer r.handlers.Done()

	if r.evidence != nil {
		r.serveObserved(w, req)
		return
	}
	if (req.Method != "GET" && req.Method != "HEAD") || req.URL.IsAbs() || req.URL.Host != "" ||
		req.URL.RawQuery != "" || req.URL.ForceQuery || req.URL.Fragment != "" || !registryPath(req.URL.Path) {
		r.record("request", false)
		http.Error(w, "registry policy denied request", http.StatusForbidden)
		return
	}
	kind := "metadata"
	if strings.Contains(req.URL.Path, "/-/") {
		kind = "tarball"
	}
	r.record(kind, true)
	target := *req.URL
	target.Scheme, target.Host = "https", registryHost
	upstream, err := http.NewRequestWithContext(req.Context(), req.Method, target.String(), nil)
	if err != nil {
		http.Error(w, "invalid registry URL", http.StatusBadRequest)
		return
	}
	if v := req.Header.Get("Accept"); v != "" {
		upstream.Header.Set("Accept", v)
	}
	res, err := r.client.Do(upstream)
	if err != nil {
		http.Error(w, "registry fetch failed", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Encoding", "ETag", "Cache-Control"} {
		if v := res.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	if kind == "tarball" && req.Method == "GET" && res.StatusCode == http.StatusOK {
		r.copyTarball(w, res.Body, req.URL.Path, res.ContentLength)
	} else {
		io.Copy(w, res.Body)
	}
}

func (r *registry) copyTarball(dst io.Writer, src io.Reader, path string, size int64) {
	hashes := map[string]hash.Hash{"sha1": sha1.New(), "sha256": sha256.New(), "sha384": sha512.New384(), "sha512": sha512.New()}
	writers := []io.Writer{dst}
	for _, hash := range hashes {
		writers = append(writers, hash)
	}
	n, err := io.Copy(io.MultiWriter(writers...), src)
	if err != nil || size >= 0 && n != size {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := r.tarballs[path]
	if seen == nil {
		seen = map[string]bool{}
		r.tarballs[path] = seen
	}
	for name, hash := range hashes {
		seen[name+"-"+base64.StdEncoding.EncodeToString(hash.Sum(nil))] = true
	}
}
