// Package mpesa talks to Safaricom Daraja: OAuth token + STK push, and parses the callback.
package mpesa

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type Client struct {
	base, key, secret, shortcode, passkey, txnType string
	http                                           *http.Client
	mu                                             sync.Mutex
	token                                          string
	expires                                        time.Time
}

func New(env, key, secret, shortcode, passkey, txnType string) *Client {
	base := "https://sandbox.safaricom.co.ke"
	if env == "production" {
		base = "https://api.safaricom.co.ke"
	}
	return &Client{base: base, key: key, secret: secret, shortcode: shortcode, passkey: passkey, txnType: txnType,
		http: &http.Client{Timeout: 20 * time.Second}}
}

type STKRequest struct {
	Phone       string // 2547XXXXXXXX
	AmountKES   int64
	Reference   string // max 12 chars
	Description string // max 13 chars
	CallbackURL string
}

type STKResponse struct {
	MerchantRequestID string
	CheckoutRequestID string
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/oauth/v1/generate?grant_type=client_credentials", nil)
	req.SetBasicAuth(c.key, c.secret)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mpesa oauth: status %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   string `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("mpesa oauth: bad response")
	}
	secs, _ := strconv.Atoi(out.ExpiresIn)
	if secs < 60 {
		secs = 3000
	}
	c.token, c.expires = out.AccessToken, time.Now().Add(time.Duration(secs-60)*time.Second)
	return c.token, nil
}

func (c *Client) STKPush(ctx context.Context, r STKRequest) (STKResponse, error) {
	tok, err := c.accessToken(ctx)
	if err != nil {
		return STKResponse{}, err
	}
	ts := time.Now().In(time.FixedZone("EAT", 3*3600)).Format("20060102150405")
	pass := base64.StdEncoding.EncodeToString([]byte(c.shortcode + c.passkey + ts))
	payload, _ := json.Marshal(map[string]any{
		"BusinessShortCode": c.shortcode, "Password": pass, "Timestamp": ts, "TransactionType": c.txnType,
		"Amount": r.AmountKES, "PartyA": r.Phone, "PartyB": c.shortcode, "PhoneNumber": r.Phone,
		"CallBackURL": r.CallbackURL, "AccountReference": r.Reference, "TransactionDesc": r.Description,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/mpesa/stkpush/v1/processrequest", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return STKResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var out struct {
		MerchantRequestID string `json:"MerchantRequestID"`
		CheckoutRequestID string `json:"CheckoutRequestID"`
		ResponseCode      string `json:"ResponseCode"`
		ErrorMessage      string `json:"errorMessage"`
	}
	_ = json.Unmarshal(body, &out)
	if resp.StatusCode != http.StatusOK || out.ResponseCode != "0" || out.CheckoutRequestID == "" {
		return STKResponse{}, fmt.Errorf("mpesa stkpush: status %d code %q %s", resp.StatusCode, out.ResponseCode, out.ErrorMessage)
	}
	return STKResponse{MerchantRequestID: out.MerchantRequestID, CheckoutRequestID: out.CheckoutRequestID}, nil
}

// Callback is what Daraja posts to us once the donor answers (or ignores) the phone prompt.
type Callback struct {
	MerchantRequestID string
	CheckoutRequestID string
	ResultCode        int
	ResultDesc        string
	AmountKES         float64
	Receipt           string
	Phone             string
}

func ParseCallback(r io.Reader) (Callback, error) {
	var in struct {
		Body struct {
			Stk struct {
				MerchantRequestID string `json:"MerchantRequestID"`
				CheckoutRequestID string `json:"CheckoutRequestID"`
				ResultCode        int    `json:"ResultCode"`
				ResultDesc        string `json:"ResultDesc"`
				Meta              struct {
					Item []struct {
						Name  string          `json:"Name"`
						Value json.RawMessage `json:"Value"`
					} `json:"Item"`
				} `json:"CallbackMetadata"`
			} `json:"stkCallback"`
		} `json:"Body"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 1<<16)).Decode(&in); err != nil {
		return Callback{}, err
	}
	s := in.Body.Stk
	if s.CheckoutRequestID == "" {
		return Callback{}, errors.New("missing CheckoutRequestID")
	}
	cb := Callback{MerchantRequestID: s.MerchantRequestID, CheckoutRequestID: s.CheckoutRequestID, ResultCode: s.ResultCode, ResultDesc: s.ResultDesc}
	for _, it := range s.Meta.Item {
		var str string
		var num float64
		switch it.Name {
		case "Amount":
			if json.Unmarshal(it.Value, &num) == nil {
				cb.AmountKES = num
			}
		case "MpesaReceiptNumber":
			if json.Unmarshal(it.Value, &str) == nil {
				cb.Receipt = str
			}
		case "PhoneNumber":
			if json.Unmarshal(it.Value, &num) == nil {
				cb.Phone = strconv.FormatInt(int64(num), 10)
			} else if json.Unmarshal(it.Value, &str) == nil {
				cb.Phone = str
			}
		}
	}
	return cb, nil
}
