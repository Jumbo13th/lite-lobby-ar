// Command ll-verify-testsite serves the website side of ll-verify/1 over https for test hosts.
// It keeps its self-signed certificate in -dir/testsite.crt, for SSL_CERT_FILE to trust.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify/verifytest"
)

var version = "dev"

func main() {
	listen := flag.String("listen", "127.0.0.1:8443", "address to serve https on")
	dir := flag.String("dir", ".", "folder for testsite.crt and testsite.key, created if missing")
	delay := flag.Duration("delay", 0, "wait this long before every answer")
	refuse := flag.Bool("refuse", false, "refuse every signature")
	showVersion := flag.Bool("version", false, "print the version and exit")
	keys := map[string]string{}
	players := map[string]verifytest.Player{}
	bans := map[string]string{}
	var unknown []string
	flag.Func("key", "name=key of a server it accepts (repeatable)", func(v string) error {
		name, key, ok := strings.Cut(v, "=")
		if !ok || name == "" || key == "" {
			return errors.New("want name=key")
		}
		keys[name] = key
		return nil
	})
	flag.Func("player", "identity=callsign[:TAG] of a registered player (repeatable)", func(v string) error {
		id, rest, ok := strings.Cut(v, "=")
		if !ok || id == "" {
			return errors.New("want identity=callsign[:TAG]")
		}
		callsign, tag, _ := strings.Cut(rest, ":")
		players[id] = verifytest.Player{Callsign: callsign, Tag: tag}
		return nil
	})
	flag.Func("ban", "identity=reason of a banned player (repeatable)", func(v string) error {
		id, reason, ok := strings.Cut(v, "=")
		if !ok || id == "" {
			return errors.New("want identity=reason")
		}
		bans[id] = reason
		return nil
	})
	flag.Func("unknown", "identity answered as not registered (repeatable)", func(v string) error {
		unknown = append(unknown, v)
		return nil
	})
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if len(keys) == 0 {
		log.Error("at least one -key is required")
		os.Exit(2)
	}

	site := verifytest.NewSite(keys, nil)
	for id, p := range players {
		site.AddPlayer(id, p)
	}
	for id, reason := range bans {
		site.Ban(id, reason)
	}
	for _, id := range unknown {
		site.SetUnknown(id, true)
	}
	site.SetDelay(*delay)
	site.SetRefuse(*refuse)
	site.OnRequest = func(r verifytest.Request) {
		log.Info("request", "method", r.Method, "path", r.Path, "auth", r.Auth, "secret", carriesSecret(r))
	}
	site.OnReport = func(server, body string) {
		log.Info("report", "server", server, "body", body)
	}

	cert, err := certificate(*dir)
	if err != nil {
		log.Error("certificate", "error", err)
		os.Exit(1)
	}
	srv := &http.Server{
		Addr:              *listen,
		Handler:           site,
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
	}
	log.Info("serving", "listen", *listen, "certificate", filepath.Join(*dir, "testsite.crt"))
	if err := srv.ListenAndServeTLS("", ""); err != nil {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func carriesSecret(r verifytest.Request) bool {
	if strings.Contains(strings.ToLower(r.Path+"?"+r.Query), "secret") {
		return true
	}
	for name, values := range r.Header {
		if strings.Contains(strings.ToLower(name+strings.Join(values, "")), "secret") {
			return true
		}
	}
	return false
}

// certificate reuses the one an earlier start wrote: a running ll-verify reads the certificates
// it trusts once, so a new one on every restart would fail each scenario's connections and
// answer them from memory.
func certificate(dir string) (tls.Certificate, error) {
	crtFile, keyFile := filepath.Join(dir, "testsite.crt"), filepath.Join(dir, "testsite.key")
	if cert, err := tls.LoadX509KeyPair(crtFile, keyFile); err == nil && time.Now().Add(time.Hour).Before(cert.Leaf.NotAfter) {
		return cert, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return tls.Certificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "ll-verify-testsite"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(30 * 24 * time.Hour),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:              []string{"localhost"},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(crtFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
