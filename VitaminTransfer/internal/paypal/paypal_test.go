package paypal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func fake(t *testing.T, capture string) (*Client, *map[string]any, *string) {
	var created map[string]any
	var reqID string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/oauth2/token":
			_, _ = w.Write([]byte(`{"access_token":"T","expires_in":32400}`))
		case r.URL.Path == "/v2/checkout/orders" && r.Method == "POST":
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":"5O190127","status":"CREATED","links":[{"href":"https://x/self","rel":"self"},{"href":"https://paypal.test/checkoutnow?token=5O190127","rel":"approve"}]}`))
		case r.URL.Path == "/v2/checkout/orders/5O190127/capture":
			reqID = r.Header.Get("PayPal-Request-Id")
			_, _ = w.Write([]byte(capture))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(ts.Close)
	c := New("sandbox", "id", "secret")
	c.base = ts.URL
	return c, &created, &reqID
}

func TestCreateOrderAndCapture(t *testing.T) {
	c, created, reqID := fake(t, `{"id":"5O190127","status":"COMPLETED","purchase_units":[{"payments":{"captures":[{"id":"CAP9","status":"COMPLETED","amount":{"currency_code":"USD","value":"25.00"}}]}}]}`)
	o, err := c.CreateOrder(context.Background(), OrderRequest{DonationID: "d1", Value: "25.00", Currency: "USD", Description: "Donation", ReturnURL: "https://x/r", CancelURL: "https://x/c"})
	if err != nil || o.ID != "5O190127" || o.ApproveURL != "https://paypal.test/checkoutnow?token=5O190127" {
		t.Fatalf("%+v %v", o, err)
	}
	pu := (*created)["purchase_units"].([]any)[0].(map[string]any)
	if pu["amount"].(map[string]any)["value"] != "25.00" || (*created)["intent"] != "CAPTURE" {
		t.Fatalf("bad order body: %+v", *created)
	}
	cp, err := c.Capture(context.Background(), "5O190127", "d1")
	if err != nil || cp.Status != "COMPLETED" || cp.Value != "25.00" || cp.Currency != "USD" || cp.CaptureID != "CAP9" {
		t.Fatalf("%+v %v", cp, err)
	}
	if *reqID != "d1" {
		t.Fatal("capture must send an idempotency key")
	}
}

func TestCapturePendingIsNotCompleted(t *testing.T) {
	c, _, _ := fake(t, `{"id":"5O190127","status":"COMPLETED","purchase_units":[{"payments":{"captures":[{"id":"CAP9","status":"PENDING","amount":{"currency_code":"USD","value":"25.00"}}]}}]}`)
	cp, err := c.Capture(context.Background(), "5O190127", "d1")
	if err != nil || cp.Status != "PENDING" {
		t.Fatalf("a pending capture must not look completed: %+v %v", cp, err)
	}
}
