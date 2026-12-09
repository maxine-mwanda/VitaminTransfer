package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"vitamintransfer/internal/config"
	"vitamintransfer/internal/mpesa"
	"vitamintransfer/internal/paypal"
	"vitamintransfer/internal/store"
)

type fakeSTK struct {
	err  error
	last mpesa.STKRequest
}

func (f *fakeSTK) STKPush(_ context.Context, r mpesa.STKRequest) (mpesa.STKResponse, error) {
	f.last = r
	if f.err != nil {
		return mpesa.STKResponse{}, f.err
	}
	return mpesa.STKResponse{MerchantRequestID: "m-1", CheckoutRequestID: "ws_CO_1"}, nil
}

type fakePP struct {
	capture paypal.Capture
	err     error
	calls   int
}

func (f *fakePP) CreateOrder(_ context.Context, r paypal.OrderRequest) (paypal.Order, error) {
	return paypal.Order{ID: "ORDER1", ApproveURL: "https://paypal.test/approve?token=ORDER1"}, nil
}
func (f *fakePP) Capture(_ context.Context, id, key string) (paypal.Capture, error) {
	f.calls++
	return f.capture, f.err
}

type fakeMail struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeMail) Send(to, _, subject, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to+"|"+subject)
	return nil
}

type env struct {
	srv  *httptest.Server
	st   *store.FileStore
	stk  *fakeSTK
	pp   *fakePP
	mail *fakeMail
}

func setup(t *testing.T, mut func(*config.Config)) env {
	t.Helper()
	dir := t.TempDir()
	static := filepath.Join(dir, "public")
	_ = os.MkdirAll(filepath.Join(static, "donate"), 0o755)
	_ = os.WriteFile(filepath.Join(static, "index.html"), []byte("<h1>home</h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(static, "404.html"), []byte("nope"), 0o644)
	cfg := config.Config{StaticDir: static, PublicBaseURL: "https://example.org", MpesaCallbackSecret: "s3cret",
		MinKES: 10, MaxKES: 250000, MinUSD: 1, MaxUSD: 5000, MailTo: "info@example.org"}
	if mut != nil {
		mut(&cfg)
	}
	st, err := store.OpenFile(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	e := env{st: st, stk: &fakeSTK{}, pp: &fakePP{}, mail: &fakeMail{}}
	s := New(cfg, st, e.stk, e.pp, e.mail, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.donateLimit = newLimiter(1000, time.Minute) // validation tests send many requests from one IP
	e.srv = httptest.NewServer(s.Handler())
	t.Cleanup(e.srv.Close)
	return e
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

const goodMpesa = `{"name":"Wanjiru","email":"w@example.com","phone":"0712 345 678","amount":500,"currency":"KES","method":"mpesa"}`

func callbackBody(code int, amount float64, receipt string) string {
	if code != 0 {
		return `{"Body":{"stkCallback":{"MerchantRequestID":"m-1","CheckoutRequestID":"ws_CO_1","ResultCode":` + itoa(code) + `,"ResultDesc":"x"}}}`
	}
	return `{"Body":{"stkCallback":{"MerchantRequestID":"m-1","CheckoutRequestID":"ws_CO_1","ResultCode":0,"ResultDesc":"ok","CallbackMetadata":{"Item":[{"Name":"Amount","Value":` +
		ftoa(amount) + `},{"Name":"MpesaReceiptNumber","Value":"` + receipt + `"},{"Name":"PhoneNumber","Value":254712345678}]}}}}`
}

func itoa(i int) string     { return strconv.Itoa(i) }
func ftoa(f float64) string { return string(appendFloat(nil, f)) }

func TestMpesaHappyPath(t *testing.T) {
	e := setup(t, nil)
	code, body := post(t, e.srv.URL+"/api/donate", goodMpesa)
	if code != 202 || !strings.Contains(body, "donationId") {
		t.Fatalf("donate: %d %s", code, body)
	}
	if e.stk.last.Phone != "254712345678" || e.stk.last.AmountKES != 500 {
		t.Fatalf("bad STK request: %+v", e.stk.last)
	}
	if !strings.HasSuffix(e.stk.last.CallbackURL, "/api/mpesa/callback/s3cret") {
		t.Fatalf("callback url: %s", e.stk.last.CallbackURL)
	}
	id := between(body, `"donationId":"`, `"`)

	code, body = get(t, e.srv.URL+"/api/donations/"+id+"/status")
	if !strings.Contains(body, `"pending"`) {
		t.Fatalf("expected pending: %d %s", code, body)
	}
	if c, _ := post(t, e.srv.URL+"/api/mpesa/callback/s3cret", callbackBody(0, 500, "QGH1ABC")); c != 200 {
		t.Fatalf("callback status %d", c)
	}
	_, body = get(t, e.srv.URL+"/api/donations/"+id+"/status")
	if !strings.Contains(body, `"paid"`) {
		t.Fatalf("expected paid: %s", body)
	}
	// duplicate delivery must not double-send receipts
	post(t, e.srv.URL+"/api/mpesa/callback/s3cret", callbackBody(0, 500, "QGH1ABC"))
	waitMail(t, e, 2)
}

func TestMpesaCallbackRejectsWrongSecret(t *testing.T) {
	e := setup(t, nil)
	post(t, e.srv.URL+"/api/donate", goodMpesa)
	if c, _ := post(t, e.srv.URL+"/api/mpesa/callback/wrong", callbackBody(0, 500, "X")); c != 404 {
		t.Fatalf("want 404, got %d", c)
	}
	d, _ := e.st.FindByCheckoutID("ws_CO_1")
	if d.Status != store.Pending {
		t.Fatalf("status changed to %s", d.Status)
	}
}

func TestMpesaAmountMismatchGoesToReview(t *testing.T) {
	e := setup(t, nil)
	post(t, e.srv.URL+"/api/donate", goodMpesa)
	post(t, e.srv.URL+"/api/mpesa/callback/s3cret", callbackBody(0, 1, "X"))
	d, _ := e.st.FindByCheckoutID("ws_CO_1")
	if d.Status != store.Review {
		t.Fatalf("want review, got %s", d.Status)
	}
}

func TestMpesaUserCancelled(t *testing.T) {
	e := setup(t, nil)
	post(t, e.srv.URL+"/api/donate", goodMpesa)
	post(t, e.srv.URL+"/api/mpesa/callback/s3cret", callbackBody(1032, 0, ""))
	d, _ := e.st.FindByCheckoutID("ws_CO_1")
	if d.Status != store.Cancelled || !strings.Contains(d.Message, "not been charged") {
		t.Fatalf("got %s %q", d.Status, d.Message)
	}
}

func TestMpesaGatewayErrorMarksFailed(t *testing.T) {
	e := setup(t, nil)
	e.stk.err = errors.New("boom secret detail")
	code, body := post(t, e.srv.URL+"/api/donate", goodMpesa)
	if code != 502 || strings.Contains(body, "boom") {
		t.Fatalf("got %d %s (internal error text must not leak)", code, body)
	}
}

func TestDonateValidation(t *testing.T) {
	e := setup(t, nil)
	cases := map[string]string{
		"no name":        `{"name":"","email":"a@b.co","phone":"0712345678","amount":100,"method":"mpesa"}`,
		"bad email":      `{"name":"A","email":"nope","phone":"0712345678","amount":100,"method":"mpesa"}`,
		"header inject":  `{"name":"A\r\nBcc: x@y.z","email":"a@b.co","phone":"0712345678","amount":100,"method":"mpesa"}`,
		"bad phone":      `{"name":"A","email":"a@b.co","phone":"12345","amount":100,"method":"mpesa"}`,
		"zero amount":    `{"name":"A","email":"a@b.co","phone":"0712345678","amount":0,"method":"mpesa"}`,
		"negative":       `{"name":"A","email":"a@b.co","phone":"0712345678","amount":-5,"method":"mpesa"}`,
		"too small":      `{"name":"A","email":"a@b.co","phone":"0712345678","amount":5,"method":"mpesa"}`,
		"too large":      `{"name":"A","email":"a@b.co","phone":"0712345678","amount":300000,"method":"mpesa"}`,
		"fractional kes": `{"name":"A","email":"a@b.co","phone":"0712345678","amount":100.5,"method":"mpesa"}`,
		"usd with mpesa": `{"name":"A","email":"a@b.co","phone":"0712345678","amount":100,"currency":"USD","method":"mpesa"}`,
		"kes with card":  `{"name":"A","email":"a@b.co","amount":100,"currency":"KES","method":"card"}`,
		"unknown method": `{"name":"A","email":"a@b.co","amount":100,"method":"cash"}`,
		"monthly off":    `{"name":"A","email":"a@b.co","phone":"0712345678","amount":100,"method":"mpesa","frequency":"monthly"}`,
		"extra json":     goodMpesa + `{"x":1}`,
		"not json":       `hello`,
	}
	for name, body := range cases {
		if code, resp := post(t, e.srv.URL+"/api/donate", body); code != 400 {
			t.Errorf("%s: want 400, got %d (%s)", name, code, resp)
		}
	}
	resp, _ := http.Post(e.srv.URL+"/api/donate", "text/plain", strings.NewReader(goodMpesa))
	if resp.StatusCode != 415 {
		t.Errorf("text/plain: want 415, got %d", resp.StatusCode)
	}
}

func TestMpesaNotConfigured(t *testing.T) {
	e := setup(t, nil)
	s := New(config.Config{StaticDir: t.TempDir(), MinKES: 10, MaxKES: 250000}, e.st, nil, nil, &fakeMail{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	if code, _ := post(t, ts.URL+"/api/donate", goodMpesa); code != 503 {
		t.Fatalf("want 503, got %d", code)
	}
}

func TestPayPalFlow(t *testing.T) {
	e := setup(t, nil)
	body := `{"name":"Sam","email":"s@example.com","amount":25,"currency":"USD","method":"card"}`
	code, resp := post(t, e.srv.URL+"/api/donate", body)
	if code != 200 || !strings.Contains(resp, "paypal.test/approve") {
		t.Fatalf("donate: %d %s", code, resp)
	}
	e.pp.capture = paypal.Capture{Status: "COMPLETED", Value: "25.00", Currency: "USD", CaptureID: "CAP1"}
	r, _ := noRedirect().Get(e.srv.URL + "/api/paypal/return?token=ORDER1")
	if r.StatusCode != 303 || r.Header.Get("Location") != "/donate/thanks/" {
		t.Fatalf("return: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	// refreshing the return URL must not capture twice
	noRedirect().Get(e.srv.URL + "/api/paypal/return?token=ORDER1")
	if e.pp.calls != 1 {
		t.Fatalf("captured %d times", e.pp.calls)
	}
	d, _ := e.st.FindByPayPalOrder("ORDER1")
	if d.Status != store.Paid || d.Receipt != "CAP1" {
		t.Fatalf("got %+v", d)
	}
}

func TestPayPalAmountMismatchAndFailure(t *testing.T) {
	e := setup(t, nil)
	post(t, e.srv.URL+"/api/donate", `{"name":"Sam","email":"s@example.com","amount":25,"method":"card"}`)
	e.pp.capture = paypal.Capture{Status: "COMPLETED", Value: "1.00", Currency: "USD", CaptureID: "CAP1"}
	noRedirect().Get(e.srv.URL + "/api/paypal/return?token=ORDER1")
	if d, _ := e.st.FindByPayPalOrder("ORDER1"); d.Status != store.Review {
		t.Fatalf("want review, got %s", d.Status)
	}
	e2 := setup(t, nil)
	post(t, e2.srv.URL+"/api/donate", `{"name":"Sam","email":"s@example.com","amount":25,"method":"card"}`)
	e2.pp.err = errors.New("declined")
	r, _ := noRedirect().Get(e2.srv.URL + "/api/paypal/return?token=ORDER1")
	if r.Header.Get("Location") != "/donate/failed/" {
		t.Fatalf("location %s", r.Header.Get("Location"))
	}
	if r, _ = noRedirect().Get(e2.srv.URL + "/api/paypal/return?token=NOPE"); r.Header.Get("Location") != "/donate/failed/" {
		t.Fatalf("unknown token must go to failed")
	}
}

func TestPayPalCancel(t *testing.T) {
	e := setup(t, nil)
	post(t, e.srv.URL+"/api/donate", `{"name":"Sam","email":"s@example.com","amount":25,"method":"card"}`)
	r, _ := noRedirect().Get(e.srv.URL + "/api/paypal/cancel?token=ORDER1")
	if r.Header.Get("Location") != "/donate/cancelled/" {
		t.Fatalf("location %s", r.Header.Get("Location"))
	}
	if d, _ := e.st.FindByPayPalOrder("ORDER1"); d.Status != store.Cancelled {
		t.Fatalf("status %s", d.Status)
	}
}

func TestMonthlyWhenEnabled(t *testing.T) {
	e := setup(t, func(c *config.Config) { c.RecurringEnabled = true })
	body := `{"name":"A","email":"a@b.co","phone":"0712345678","amount":100,"method":"mpesa","frequency":"monthly"}`
	if code, resp := post(t, e.srv.URL+"/api/donate", body); code != 202 {
		t.Fatalf("%d %s", code, resp)
	}
}

func TestContactAndNewsletter(t *testing.T) {
	e := setup(t, nil)
	good := `{"first":"Amina","last":"O","email":"amina@example.com","subject":"Hello","message":"Can we partner?"}`
	if code, resp := post(t, e.srv.URL+"/api/contact", good); code != 200 {
		t.Fatalf("%d %s", code, resp)
	}
	waitMail(t, e, 1)
	for name, body := range map[string]string{
		"no message":     `{"first":"A","email":"a@b.co","message":""}`,
		"subject inject": `{"first":"A","email":"a@b.co","subject":"hi\nBcc: x@y.z","message":"m"}`,
		"huge":           `{"first":"A","email":"a@b.co","message":"` + strings.Repeat("x", 6000) + `"}`,
	} {
		if code, _ := post(t, e.srv.URL+"/api/contact", body); code != 400 {
			t.Errorf("%s: want 400, got %d", name, code)
		}
	}
	for i := 0; i < 2; i++ {
		c1, b1 := post(t, e.srv.URL+"/api/newsletter", `{"email":"Reader@Example.com"}`)
		if c1 != 200 || !strings.Contains(b1, "on the list") {
			t.Fatalf("%d %s", c1, b1)
		}
	}
	if c, _ := post(t, e.srv.URL+"/api/newsletter", `{"email":"bad"}`); c != 400 {
		t.Fatalf("want 400, got %d", c)
	}
}

func TestRateLimit(t *testing.T) {
	e := setup(t, nil)
	var last int
	for i := 0; i < 7; i++ {
		last, _ = post(t, e.srv.URL+"/api/newsletter", `{"email":"a@b.co"}`)
	}
	if last != 429 {
		t.Fatalf("want 429, got %d", last)
	}
}

func TestStaticAndHeaders(t *testing.T) {
	e := setup(t, nil)
	r, _ := http.Get(e.srv.URL + "/")
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || !strings.Contains(string(b), "home") {
		t.Fatalf("home: %d %s", r.StatusCode, b)
	}
	if r.Header.Get("Content-Security-Policy") == "" || r.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatal("security headers missing")
	}
	r, _ = http.Get(e.srv.URL + "/missing")
	b, _ = io.ReadAll(r.Body)
	if r.StatusCode != 404 || string(b) != "nope" {
		t.Fatalf("404: %d %s", r.StatusCode, b)
	}
	r, _ = http.Get(e.srv.URL + "/../../etc/passwd")
	if r.StatusCode != 404 && r.StatusCode != 400 {
		t.Fatalf("traversal: %d", r.StatusCode)
	}
	r, _ = http.Get(e.srv.URL + "/api/nothing")
	if r.StatusCode != 404 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("api 404: %d", r.StatusCode)
	}
}

func TestNormalisePhone(t *testing.T) {
	for in, want := range map[string]string{"0712345678": "254712345678", "+254 712 345 678": "254712345678", "712345678": "254712345678", "0112345678": "254112345678"} {
		if got, err := normalisePhone(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "0212345678", "07123", "abcdefghij", "2547123456789"} {
		if _, err := normalisePhone(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestToMinor(t *testing.T) {
	if m, err := toMinor(25.5); err != nil || m != 2550 {
		t.Fatalf("%d %v", m, err)
	}
	if m, err := toMinor(0.1 + 0.2); err != nil || m != 30 {
		t.Fatalf("float noise: %d %v", m, err)
	}
	if _, err := toMinor(1.005); err == nil {
		t.Fatal("three decimals must be rejected")
	}
}

// helpers
func get(t *testing.T, url string) (int, string) {
	t.Helper()
	r, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	return s[:strings.Index(s, b)]
}

func waitMail(t *testing.T, e env, want int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		e.mail.mu.Lock()
		n := len(e.mail.sent)
		e.mail.mu.Unlock()
		if n == want {
			return
		}
		if n > want {
			t.Fatalf("sent %d mails, want %d: %v", n, want, e.mail.sent)
		}
		sleepMs(20)
	}
	t.Fatalf("timed out waiting for %d mails, got %v", want, e.mail.sent)
}
