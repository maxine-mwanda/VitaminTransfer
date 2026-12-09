package mpesa

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseCallbackSuccess(t *testing.T) {
	in := `{"Body":{"stkCallback":{"MerchantRequestID":"m","CheckoutRequestID":"c","ResultCode":0,"ResultDesc":"ok","CallbackMetadata":{"Item":[{"Name":"Amount","Value":500.0},{"Name":"MpesaReceiptNumber","Value":"QGH1"},{"Name":"TransactionDate","Value":20261203101010},{"Name":"PhoneNumber","Value":254712345678}]}}}}`
	cb, err := ParseCallback(strings.NewReader(in))
	if err != nil || cb.CheckoutRequestID != "c" || cb.AmountKES != 500 || cb.Receipt != "QGH1" || cb.Phone != "254712345678" {
		t.Fatalf("%+v %v", cb, err)
	}
}

func TestParseCallbackFailureHasNoMetadata(t *testing.T) {
	in := `{"Body":{"stkCallback":{"MerchantRequestID":"m","CheckoutRequestID":"c","ResultCode":1032,"ResultDesc":"Request cancelled by user"}}}`
	cb, err := ParseCallback(strings.NewReader(in))
	if err != nil || cb.ResultCode != 1032 || cb.Receipt != "" {
		t.Fatalf("%+v %v", cb, err)
	}
}

func TestParseCallbackRejectsGarbage(t *testing.T) {
	for _, in := range []string{``, `{}`, `{"Body":{"stkCallback":{}}}`, `[1,2]`} {
		if _, err := ParseCallback(strings.NewReader(in)); err == nil {
			t.Errorf("%q should fail", in)
		}
	}
}

func TestSTKPushAgainstFakeDaraja(t *testing.T) {
	var gotAuth string
	var pushed map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/v1/generate":
			u, p, _ := r.BasicAuth()
			if u != "key" || p != "secret" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"TOK","expires_in":"3599"}`))
		case "/mpesa/stkpush/v1/processrequest":
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&pushed)
			_, _ = w.Write([]byte(`{"MerchantRequestID":"m1","CheckoutRequestID":"ws_CO_9","ResponseCode":"0","ResponseDescription":"Success"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer ts.Close()
	c := New("sandbox", "key", "secret", "174379", "PASSKEY", "CustomerPayBillOnline")
	c.base = ts.URL
	res, err := c.STKPush(context.Background(), STKRequest{Phone: "254712345678", AmountKES: 500, Reference: "VITAMIN", Description: "Donation", CallbackURL: "https://x/cb"})
	if err != nil || res.CheckoutRequestID != "ws_CO_9" {
		t.Fatalf("%+v %v", res, err)
	}
	if gotAuth != "Bearer TOK" || pushed["Amount"].(float64) != 500 || pushed["PartyA"] != "254712345678" || pushed["BusinessShortCode"] != "174379" {
		t.Fatalf("bad request: %s %+v", gotAuth, pushed)
	}
	ts2 := pushed["Timestamp"].(string)
	want := base64.StdEncoding.EncodeToString([]byte("174379PASSKEY" + ts2))
	if pushed["Password"] != want {
		t.Fatal("password must be base64(shortcode+passkey+timestamp)")
	}
}

func TestSTKPushRejectedByDaraja(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v1/generate" {
			_, _ = w.Write([]byte(`{"access_token":"TOK","expires_in":"3599"}`))
			return
		}
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"requestId":"x","errorCode":"400.002.02","errorMessage":"Bad Request - Invalid PhoneNumber"}`))
	}))
	defer ts.Close()
	c := New("sandbox", "key", "secret", "174379", "P", "CustomerPayBillOnline")
	c.base = ts.URL
	if _, err := c.STKPush(context.Background(), STKRequest{Phone: "1"}); err == nil {
		t.Fatal("expected an error")
	}
}
