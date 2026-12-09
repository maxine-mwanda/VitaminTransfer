// Package api holds the HTTP handlers: donations (M-Pesa and PayPal), contact, newsletter and static files.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"vitamintransfer/internal/config"
	"vitamintransfer/internal/mailer"
	"vitamintransfer/internal/mpesa"
	"vitamintransfer/internal/paypal"
	"vitamintransfer/internal/store"
)

// Gateways are interfaces so tests (and future providers) can swap them.
type STKPusher interface {
	STKPush(ctx context.Context, r mpesa.STKRequest) (mpesa.STKResponse, error)
}

type PayPalGateway interface {
	CreateOrder(ctx context.Context, r paypal.OrderRequest) (paypal.Order, error)
	Capture(ctx context.Context, orderID, idempotencyKey string) (paypal.Capture, error)
}

type Server struct {
	cfg   config.Config
	store store.Store
	stk   STKPusher     // nil when M-Pesa is not configured
	pp    PayPalGateway // nil when PayPal is not configured
	mail  mailer.Mailer
	log   *slog.Logger

	donateLimit, contactLimit, newsLimit *limiter
}

func New(cfg config.Config, st store.Store, stk STKPusher, pp PayPalGateway, m mailer.Mailer, log *slog.Logger) *Server {
	return &Server{cfg: cfg, store: st, stk: stk, pp: pp, mail: m, log: log,
		donateLimit:  newLimiter(10, time.Minute),
		contactLimit: newLimiter(5, time.Minute),
		newsLimit:    newLimiter(5, time.Minute)}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "mpesa": s.stk != nil, "paypal": s.pp != nil, "mail": s.cfg.MailEnabled()})
	})
	mux.HandleFunc("POST /api/donate", s.limit(s.donateLimit, s.handleDonate))
	mux.HandleFunc("GET /api/donations/{id}/status", s.handleStatus)
	mux.HandleFunc("POST /api/mpesa/callback/{secret}", s.handleMpesaCallback)
	mux.HandleFunc("GET /api/paypal/return", s.handlePayPalReturn)
	mux.HandleFunc("GET /api/paypal/cancel", s.handlePayPalCancel)
	mux.HandleFunc("POST /api/contact", s.limit(s.contactLimit, s.handleContact))
	mux.HandleFunc("POST /api/newsletter", s.limit(s.newsLimit, s.handleNewsletter))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found."})
	})
	mux.Handle("/", staticHandler(s.cfg.StaticDir))
	return recoverPanics(s.log, logRequests(s.log, securityHeaders(cors(s.cfg.AllowedOrigin, mux))))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// decode reads a small JSON body. It refuses other content types and oversized bodies.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "Please send JSON.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "That request could not be read.")
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "That request could not be read.")
		return false
	}
	return true
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the system RNG failing is not recoverable
	}
	return hex.EncodeToString(b)
}
