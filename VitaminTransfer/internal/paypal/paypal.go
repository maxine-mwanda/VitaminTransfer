// Package paypal creates and captures PayPal Orders (hosted checkout; card entry happens on PayPal's page).
package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Client struct {
	base, id, secret string
	http             *http.Client
	mu               sync.Mutex
	token            string
	expires          time.Time
}

func New(env, id, secret string) *Client {
	base := "https://api-m.sandbox.paypal.com"
	if env == "live" {
		base = "https://api-m.paypal.com"
	}
	return &Client{base: base, id: id, secret: secret, http: &http.Client{Timeout: 20 * time.Second}}
}

type OrderRequest struct {
	DonationID  string
	Value       string // "25.00"
	Currency    string // USD
	Description string
	ReturnURL   string
	CancelURL   string
}

type Order struct{ ID, ApproveURL string }

type Capture struct {
	Status    string
	Value     string
	Currency  string
	CaptureID string
}

func (c *Client) auth(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/oauth2/token", strings.NewReader(url.Values{"grant_type": {"client_credentials"}}.Encode()))
	req.SetBasicAuth(c.id, c.secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil || resp.StatusCode != 200 || out.AccessToken == "" {
		return "", fmt.Errorf("paypal oauth: status %d", resp.StatusCode)
	}
	if out.ExpiresIn < 120 {
		out.ExpiresIn = 600
	}
	c.token, c.expires = out.AccessToken, time.Now().Add(time.Duration(out.ExpiresIn-60)*time.Second)
	return c.token, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, reqID string, out any) (int, error) {
	tok, err := c.auth(ctx)
	if err != nil {
		return 0, err
	}
	var rd io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	if reqID != "" {
		req.Header.Set("PayPal-Request-Id", reqID) // makes retries idempotent
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<18)).Decode(out)
	return resp.StatusCode, nil
}

func (c *Client) CreateOrder(ctx context.Context, r OrderRequest) (Order, error) {
	body := map[string]any{
		"intent": "CAPTURE",
		"purchase_units": []map[string]any{{
			"reference_id": r.DonationID, "custom_id": r.DonationID, "description": r.Description,
			"amount": map[string]string{"currency_code": r.Currency, "value": r.Value},
		}},
		"application_context": map[string]string{
			"brand_name": "Vitamin Transfer", "landing_page": "BILLING", "shipping_preference": "NO_SHIPPING",
			"user_action": "PAY_NOW", "return_url": r.ReturnURL, "cancel_url": r.CancelURL,
		},
	}
	var out struct {
		ID    string                       `json:"id"`
		Links []struct{ Href, Rel string } `json:"links"`
	}
	code, err := c.do(ctx, http.MethodPost, "/v2/checkout/orders", body, r.DonationID, &out)
	if err != nil {
		return Order{}, err
	}
	if code != 200 && code != 201 {
		return Order{}, fmt.Errorf("paypal create order: status %d", code)
	}
	for _, l := range out.Links {
		if l.Rel == "approve" || l.Rel == "payer-action" {
			return Order{ID: out.ID, ApproveURL: l.Href}, nil
		}
	}
	return Order{}, errors.New("paypal create order: no approval link")
}

func (c *Client) Capture(ctx context.Context, orderID, idempotencyKey string) (Capture, error) {
	var out struct {
		Status        string `json:"status"`
		PurchaseUnits []struct {
			Payments struct {
				Captures []struct {
					ID     string `json:"id"`
					Status string `json:"status"`
					Amount struct {
						Currency string `json:"currency_code"`
						Value    string `json:"value"`
					} `json:"amount"`
				} `json:"captures"`
			} `json:"payments"`
		} `json:"purchase_units"`
	}
	code, err := c.do(ctx, http.MethodPost, "/v2/checkout/orders/"+url.PathEscape(orderID)+"/capture", map[string]any{}, idempotencyKey, &out)
	if err != nil {
		return Capture{}, err
	}
	if code != 200 && code != 201 {
		return Capture{}, fmt.Errorf("paypal capture: status %d", code)
	}
	res := Capture{Status: out.Status}
	if len(out.PurchaseUnits) > 0 && len(out.PurchaseUnits[0].Payments.Captures) > 0 {
		cp := out.PurchaseUnits[0].Payments.Captures[0]
		res.CaptureID, res.Value, res.Currency = cp.ID, cp.Amount.Value, cp.Amount.Currency
		if cp.Status != "COMPLETED" {
			res.Status = cp.Status
		}
	}
	return res, nil
}
