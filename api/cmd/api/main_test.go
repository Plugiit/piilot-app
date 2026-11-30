package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/plugiit/piilot-app/api/internal/config"
	"github.com/plugiit/piilot-app/api/internal/gateway"
	"github.com/plugiit/piilot-app/api/internal/handler"
	"github.com/plugiit/piilot-app/api/internal/middleware"
	"github.com/plugiit/piilot-app/api/internal/security"
)

// La limite de connexion compte les tentatives par adresse. Derriere
// Cloudflare, cette adresse doit etre celle du visiteur et non celle du noeud
// qui l'a relaye : sinon tous les visiteurs d'un meme noeud se partagent leurs
// tentatives. Le test monte la chaine reelle — passerelle, puis l'application
// avec son reglage de proxy — jusqu'au compteur.
func TestLaLimiteDeConnexionCompteLAdresseDuVisiteur(t *testing.T) {
	limiter := &recordingLimiter{}
	gw := startStack(t, limiter)

	cases := []struct {
		name, forwarded, connecting, want string
	}{
		{"derriere Cloudflare", "162.158.1.2", "203.0.113.7", "203.0.113.7"},
		{"derriere Cloudflare en IPv6", "2606:4700:10::ac43:1", "2001:db8::7", "2001:db8::7"},
		{"en-tete forge hors Cloudflare", "198.51.100.9", "203.0.113.7", "198.51.100.9"},
		{"sans Cloudflare", "198.51.100.9", "", "198.51.100.9"},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
			strings.NewReader(`{"email":"a@example.com","password":"peu-importe"}`))
		req.RemoteAddr = "172.18.0.3:5000" // Traefik
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", c.forwarded)
		if c.connecting != "" {
			req.Header.Set("CF-Connecting-IP", c.connecting)
		}
		rec := httptest.NewRecorder()
		gw.ServeHTTP(rec, req)

		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("%s : statut %d, attendu %d (%s)", c.name, rec.Code, http.StatusTooManyRequests, rec.Body.String())
		}
		if got, want := limiter.last(), "login:ip:"+c.want; got != want {
			t.Errorf("%s : compteur %q, attendu %q", c.name, got, want)
		}
	}
}

// startStack demarre l'application sur un port local, derriere une passerelle
// qui connait les plages de Cloudflare.
func startStack(t *testing.T, limiter handler.RateLimiter) *gateway.Gateway {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	app := newApp(config.Config{AdminOrigins: []string{"https://piilot.example.fr"}}, log)
	handler.Register(app, handler.Deps{
		Health: handler.NewHealth(nil, nil, handler.BuildInfo{Version: "test"}),
		Auth:   handler.NewAuth(unusedAuth{}, handler.CookieConfig{}, limiter, log),
		Guard:  middleware.NewGuard(security.NewTokenSigner([]byte("secret-de-test-suffisamment-long-32"), "piilot-api"), nil),
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ecoute : %v", err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.Shutdown() })

	cloudflare, err := gateway.CloudflareRanges("")
	if err != nil {
		t.Fatalf("plages de Cloudflare : %v", err)
	}
	gw := gateway.New(gateway.Config{
		Upstream:      ln.Addr().String(),
		ProbeInterval: 50 * time.Millisecond,
		// Les premieres requetes attendent que la passerelle ait elu
		// l'application.
		Hold:       5 * time.Second,
		Cloudflare: cloudflare,
	}, log)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go gw.Run(ctx)

	return gw
}

// recordingLimiter note les compteurs consultes et refuse toute tentative :
// la connexion s'arrete au premier, celui de l'adresse.
type recordingLimiter struct {
	mu   sync.Mutex
	keys []string
}

func (l *recordingLimiter) Allow(_ context.Context, key string, _ int, _ time.Duration) (bool, time.Duration, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.keys = append(l.keys, key)
	return false, time.Minute, nil
}

func (l *recordingLimiter) Reset(context.Context, string) error { return nil }

func (l *recordingLimiter) last() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.keys) == 0 {
		return ""
	}
	return l.keys[len(l.keys)-1]
}

// unusedAuth n'est jamais appele : le compteur refuse la tentative avant.
type unusedAuth struct{ handler.AuthService }
