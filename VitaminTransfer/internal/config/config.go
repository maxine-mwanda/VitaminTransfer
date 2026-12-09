// Package config reads settings from environment variables. Secrets never have defaults
// and are never logged.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port          string
	PublicBaseURL string // e.g. https://vitransfer.org (no trailing slash); used for payment callbacks
	StaticDir     string
	DataDir       string
	TrustProxy    bool // honour X-Forwarded-For when behind a reverse proxy
	AllowedOrigin []string

	RecurringEnabled bool
	MinKES, MaxKES   int64
	MinUSD, MaxUSD   int64

	MpesaEnv            string // sandbox | production
	MpesaConsumerKey    string
	MpesaConsumerSecret string
	MpesaShortcode      string
	MpesaPasskey        string
	MpesaTxnType        string // CustomerPayBillOnline | CustomerBuyGoodsOnline
	MpesaCallbackSecret string

	PayPalEnv          string // sandbox | live
	PayPalClientID     string
	PayPalClientSecret string

	SMTPHost, SMTPPort, SMTPUser, SMTPPass string
	MailFrom, MailTo                       string
}

func (c Config) MpesaEnabled() bool {
	return c.MpesaConsumerKey != "" && c.MpesaConsumerSecret != "" && c.MpesaShortcode != "" &&
		c.MpesaPasskey != "" && c.MpesaCallbackSecret != "" && c.PublicBaseURL != ""
}

func (c Config) PayPalEnabled() bool {
	return c.PayPalClientID != "" && c.PayPalClientSecret != "" && c.PublicBaseURL != ""
}

func (c Config) MailEnabled() bool { return c.SMTPHost != "" && c.MailFrom != "" }

func Load() (Config, error) {
	c := Config{
		Port:                get("PORT", "8080"),
		PublicBaseURL:       strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/"),
		StaticDir:           get("STATIC_DIR", "web/public"),
		DataDir:             get("DATA_DIR", "data"),
		TrustProxy:          os.Getenv("TRUST_PROXY") == "true",
		RecurringEnabled:    os.Getenv("RECURRING_ENABLED") == "true",
		MinKES:              num("MIN_KES", 10),
		MaxKES:              num("MAX_KES", 250000), // M-Pesa single-transaction ceiling
		MinUSD:              num("MIN_USD", 1),
		MaxUSD:              num("MAX_USD", 5000),
		MpesaEnv:            get("MPESA_ENV", "sandbox"),
		MpesaConsumerKey:    os.Getenv("MPESA_CONSUMER_KEY"),
		MpesaConsumerSecret: os.Getenv("MPESA_CONSUMER_SECRET"),
		MpesaShortcode:      os.Getenv("MPESA_SHORTCODE"),
		MpesaPasskey:        os.Getenv("MPESA_PASSKEY"),
		MpesaTxnType:        get("MPESA_TRANSACTION_TYPE", "CustomerPayBillOnline"),
		MpesaCallbackSecret: os.Getenv("MPESA_CALLBACK_SECRET"),
		PayPalEnv:           get("PAYPAL_ENV", "sandbox"),
		PayPalClientID:      os.Getenv("PAYPAL_CLIENT_ID"),
		PayPalClientSecret:  os.Getenv("PAYPAL_CLIENT_SECRET"),
		SMTPHost:            os.Getenv("SMTP_HOST"),
		SMTPPort:            get("SMTP_PORT", "587"),
		SMTPUser:            os.Getenv("SMTP_USER"),
		SMTPPass:            os.Getenv("SMTP_PASS"),
		MailFrom:            os.Getenv("MAIL_FROM"),
		MailTo:              os.Getenv("MAIL_TO"),
	}
	for _, o := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.AllowedOrigin = append(c.AllowedOrigin, o)
		}
	}
	if c.MpesaEnv != "sandbox" && c.MpesaEnv != "production" {
		return c, fmt.Errorf("MPESA_ENV must be sandbox or production")
	}
	if c.PayPalEnv != "sandbox" && c.PayPalEnv != "live" {
		return c, fmt.Errorf("PAYPAL_ENV must be sandbox or live")
	}
	if c.PublicBaseURL != "" && !strings.HasPrefix(c.PublicBaseURL, "http") {
		return c, fmt.Errorf("PUBLIC_BASE_URL must start with http:// or https://")
	}
	return c, nil
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func num(k string, def int64) int64 {
	if v, err := strconv.ParseInt(os.Getenv(k), 10, 64); err == nil && v > 0 {
		return v
	}
	return def
}
