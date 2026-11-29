package arena

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"automagik.si/lmark/internal/probe"
)

var localIPs = [3]string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}

type localCertificate struct {
	CA, Certificate, Key []byte
}

func certificate(l *ledger) (tls.Certificate, error) {
	var bundle localCertificate
	err := l.read("tls.json", &bundle)
	if errors.Is(err, os.ErrNotExist) {
		bundle, err = issueLocalCertificate(time.Now())
		if err == nil {
			err = l.write("tls.json", bundle, true)
		}
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := probe.Write(l.root, "trust.pem", bundle.CA, true); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(bundle.Certificate, bundle.Key)
}

func issueLocalCertificate(now time.Time) (localCertificate, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return localCertificate{}, err
	}
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "lmark private rehearsal CA"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return localCertificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return localCertificate{}, err
	}
	server := &x509.Certificate{
		SerialNumber: big.NewInt(2), NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, addr := range localIPs {
		server.IPAddresses = append(server.IPAddresses, net.ParseIP(addr))
	}
	der, err := x509.CreateCertificate(rand.Reader, server, ca, &key.PublicKey, caKey)
	if err != nil {
		return localCertificate{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return localCertificate{}, err
	}
	return localCertificate{
		CA:          pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		Certificate: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		Key:         pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	}, nil
}

// Serve binds exactly three distinct loopback hosts on the specified port.
// Passing zero requests an available port. ready receives the trusted origin.
func Serve(ctx context.Context, dir string, port int, ready func(string)) error {
	e, err := openEngine(dir, time.Now)
	if err != nil {
		return err
	}
	defer e.ledger.close()
	scanner, err := scrubPin()
	if err != nil {
		return err
	}
	if scanner != e.batch.Scan.ScannerDigest {
		return errors.New("serving requires the scanner binary frozen at initialization")
	}
	return serve(ctx, e, port, ready)
}

func serve(ctx context.Context, e *engine, port int, ready func(string)) error {
	cert, err := certificate(e.ledger)
	if err != nil {
		return err
	}
	var listeners [3]net.Listener
	var origins [3]string
	for i, host := range localIPs {
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		ln, err := net.Listen("tcp4", addr)
		if err != nil {
			return fmt.Errorf("binding loopback arena: %w", err)
		}
		defer ln.Close()
		listeners[i] = ln
		port = ln.Addr().(*net.TCPAddr).Port
		origins[i] = "https://" + ln.Addr().String()
	}

	handlers := [3]http.Handler{
		shell{e, origins[0], [2]string{origins[1], origins[2]}},
		newOutput(e, origins[1], origins[0], 0),
		newOutput(e, origins[2], origins[0], 1),
	}
	var servers [3]*http.Server
	finished := make(chan error, len(servers))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i, handler := range handlers {
		server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
			WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10,
			ErrorLog:  log.New(io.Discard, "", 0),
			TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}},
		}
		servers[i] = server
		go func() { finished <- server.ServeTLS(listeners[i], "", "") }()
	}
	// The loop is awakened only by a deadline, a state-changing request or shutdown.
	tickerDone := make(chan error, 1)
	go func() { tickerDone <- e.maintain(ctx) }()
	ready(origins[0])

	var result error
	tickExited := false
	select {
	case <-ctx.Done():
	case err := <-finished:
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	case result = <-tickerDone:
		tickExited = true
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	for _, server := range servers {
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			result = errors.Join(result, err)
		}
	}
	if !tickExited {
		result = errors.Join(result, <-tickerDone)
	}
	// No shutdown path may close the ledger while an accepted request holds it.
	e.mu.Lock()
	e.mu.Unlock()
	return result
}

func (e *engine) notify() {
	select {
	case e.changed <- struct{}{}:
	default:
	}
}

func (e *engine) maintain(ctx context.Context) error {
	for {
		e.mu.Lock()
		err := e.advance(e.now())
		next := e.nextDeadline()
		e.mu.Unlock()
		if err != nil {
			return err
		}
		if next.IsZero() {
			return nil
		}
		timer := time.NewTimer(max(0, next.Sub(e.now())))
		select {
		case <-timer.C:
		case <-e.changed:
		case <-ctx.Done():
			timer.Stop()
			return nil
		}
		timer.Stop()
	}
}
