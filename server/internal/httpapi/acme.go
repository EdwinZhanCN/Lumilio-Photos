package httpapi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/caddyserver/certmagic"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// The ACME transport is the old servertransport's (legacy:
// server/internal/api/servertransport/acme.go), over certmagic.
//
// TODO(port): certmagic writes its own log through its default zap logger;
// the layout lists no zap module, so its lines do not reach the server's log.

type certificateManager interface {
	ManageSync(context.Context, []string) error
	TLSConfig() *tls.Config
	HTTPChallengeHandler(http.Handler) http.Handler
	CertificateStatus() CertificateStatus
	Stop()
}

type certificateManagerFactory func(cfg config.ServerConfig, clk clock.Clock) (certificateManager, error)

type managedStatus struct {
	lastManagedAt *time.Time
	lastError     error
}

type certMagicManager struct {
	config   *certmagic.Config
	issuer   *certmagic.ACMEIssuer
	cache    *certmagic.Cache
	hostname string
	clock    clock.Clock
	stopped  atomic.Bool
	status   *cell.Cell[managedStatus]
}

func newCertMagicManager(cfg config.ServerConfig, clk clock.Clock) (certificateManager, error) {
	if err := os.MkdirAll(cfg.TLS.StoragePath, 0o700); err != nil {
		return nil, fmt.Errorf("create ACME storage %s: %w", cfg.TLS.StoragePath, err)
	}
	storageInfo, err := os.Stat(cfg.TLS.StoragePath)
	if err != nil {
		return nil, fmt.Errorf("inspect ACME storage %s: %w", cfg.TLS.StoragePath, err)
	}
	if !storageInfo.IsDir() {
		return nil, fmt.Errorf("ACME storage path is not a directory: %s", cfg.TLS.StoragePath)
	}
	if err := os.Chmod(cfg.TLS.StoragePath, 0o700); err != nil {
		return nil, fmt.Errorf("protect ACME storage %s: %w", cfg.TLS.StoragePath, err)
	}

	var magicConfig *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{
		GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) {
			if magicConfig == nil {
				return nil, errors.New("CertMagic configuration is not initialized")
			}
			return magicConfig, nil
		},
	})
	magicConfig = certmagic.New(cache, certmagic.Config{
		Storage:           &certmagic.FileStorage{Path: filepath.Clean(cfg.TLS.StoragePath)},
		DefaultServerName: cfg.TLS.Hostname,
	})
	issuerTemplate := certmagic.DefaultACME
	issuerTemplate.Email = cfg.TLS.Email
	issuerTemplate.Agreed = true
	issuer := certmagic.NewACMEIssuer(magicConfig, issuerTemplate)
	magicConfig.Issuers = []certmagic.Issuer{issuer}

	return &certMagicManager{
		config:   magicConfig,
		issuer:   issuer,
		cache:    cache,
		hostname: cfg.TLS.Hostname,
		clock:    clk,
		status:   cell.New(managedStatus{}),
	}, nil
}

func (m *certMagicManager) ManageSync(ctx context.Context, domains []string) error {
	err := m.config.ManageSync(ctx, domains)
	now := m.clock.Now().UTC()
	cell.Do(m.status, func(s *managedStatus) struct{} {
		s.lastManagedAt, s.lastError = &now, err
		return struct{}{}
	})
	return err
}

func (m *certMagicManager) TLSConfig() *tls.Config { return m.config.TLSConfig() }

func (m *certMagicManager) HTTPChallengeHandler(next http.Handler) http.Handler {
	return m.issuer.HTTPChallengeHandler(next)
}

func (m *certMagicManager) CertificateStatus() CertificateStatus {
	snap := cell.Do(m.status, func(s *managedStatus) managedStatus { return *s })
	status := CertificateStatus{Hostname: m.hostname, LastManagedAt: cloneTime(snap.lastManagedAt)}
	if snap.lastError != nil {
		status.Status = "error"
		return status
	}
	tlsConfig := m.config.TLSConfig()
	if tlsConfig.GetCertificate == nil {
		status.Status = "initializing"
		return status
	}
	certificate, err := tlsConfig.GetCertificate(&tls.ClientHelloInfo{ServerName: m.hostname, Conn: statusConn{}})
	if err != nil || certificate == nil || len(certificate.Certificate) == 0 {
		status.Status = "initializing"
		return status
	}
	leaf := certificate.Leaf
	if leaf == nil {
		leaf, err = x509.ParseCertificate(certificate.Certificate[0])
		if err != nil {
			status.Status = "error"
			return status
		}
	}
	expiresAt := leaf.NotAfter.UTC()
	status.Status = "active"
	status.ExpiresAt = &expiresAt
	return status
}

func (m *certMagicManager) Stop() {
	if m.stopped.CompareAndSwap(false, true) {
		m.cache.Stop()
	}
}

// statusConn is the connection of the hello a status probe presents. The old
// probe presented none, and certmagic dereferences it when it finds no
// certificate to log the miss (handshake.go:408), a panic in a diagnostic.
type statusConn struct{ net.Conn }

func (statusConn) RemoteAddr() net.Addr { return &net.TCPAddr{} }
func (statusConn) LocalAddr() net.Addr  { return &net.TCPAddr{} }

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func startACME(group *run.Group, d wait.Deadline, cfg config.ServerConfig, handler http.Handler, clk clock.Clock, newManager certificateManagerFactory, listen listenFunc) (*Transport, error) {
	manager, err := newManager(cfg, clk)
	if err != nil {
		return nil, fmt.Errorf("initialize ACME certificate manager: %w", err)
	}
	httpsListener, err := listen("tcp", cfg.Listen)
	if err != nil {
		manager.Stop()
		return nil, fmt.Errorf("listen for ACME HTTPS on %s: %w", cfg.Listen, err)
	}
	httpListener, err := listen("tcp", cfg.TLS.HTTPListen)
	if err != nil {
		_ = httpsListener.Close()
		manager.Stop()
		return nil, fmt.Errorf("listen for ACME HTTP challenge on %s: %w", cfg.TLS.HTTPListen, err)
	}

	httpsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		handler.ServeHTTP(w, r)
	})
	redirectHandler := manager.HTTPChallengeHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := "https://" + cfg.TLS.Hostname + r.URL.EscapedPath()
		if r.URL.EscapedPath() == "" {
			target += "/"
		}
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
	}))

	t := newTransport(group,
		[]*http.Server{newHTTPServer(cfg.Listen, httpsHandler, clk), newHTTPServer(cfg.TLS.HTTPListen, redirectHandler, clk)},
		[]net.Listener{tls.NewListener(httpsListener, manager.TLSConfig()), httpListener},
		manager,
	)

	ctx, cancel := d.Context()
	defer cancel()
	if err := manager.ManageSync(ctx, []string{cfg.TLS.Hostname}); err != nil {
		return nil, errors.Join(
			fmt.Errorf("obtain ACME certificate for %s: %w", cfg.TLS.Hostname, err),
			t.Shutdown(wait.Shutdown.Start(clk)),
		)
	}
	return t, nil
}
