package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"vitamintransfer/internal/api"
	"vitamintransfer/internal/config"
	"vitamintransfer/internal/mailer"
	"vitamintransfer/internal/mpesa"
	"vitamintransfer/internal/paypal"
	"vitamintransfer/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	st, err := store.OpenFile(cfg.DataDir)
	if err != nil {
		log.Error("open store", "err", err)
		os.Exit(1)
	}

	var stk api.STKPusher
	if cfg.MpesaEnabled() {
		stk = mpesa.New(cfg.MpesaEnv, cfg.MpesaConsumerKey, cfg.MpesaConsumerSecret, cfg.MpesaShortcode, cfg.MpesaPasskey, cfg.MpesaTxnType)
	} else {
		log.Warn("M-Pesa is not configured: set MPESA_* and PUBLIC_BASE_URL to enable it")
	}
	var pp api.PayPalGateway
	if cfg.PayPalEnabled() {
		pp = paypal.New(cfg.PayPalEnv, cfg.PayPalClientID, cfg.PayPalClientSecret)
	} else {
		log.Warn("PayPal is not configured: set PAYPAL_* and PUBLIC_BASE_URL to enable it")
	}
	var m mailer.Mailer = mailer.Noop{Log: log}
	if cfg.MailEnabled() {
		m = mailer.NewSMTP(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPass, cfg.MailFrom)
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           api.New(cfg, st, stk, pp, m, log).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Info("listening", "addr", srv.Addr, "static", cfg.StaticDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
