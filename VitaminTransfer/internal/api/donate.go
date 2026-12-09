package api

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vitamintransfer/internal/mpesa"
	"vitamintransfer/internal/paypal"
	"vitamintransfer/internal/store"
)

type donateRequest struct {
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	Phone     string  `json:"phone"`
	Amount    float64 `json:"amount"`
	Currency  string  `json:"currency"`
	Method    string  `json:"method"`
	Frequency string  `json:"frequency"`
}

func money(minor int64) string { return fmt.Sprintf("%d.%02d", minor/100, minor%100) }

func (s *Server) handleDonate(w http.ResponseWriter, r *http.Request) {
	var in donateRequest
	if !decode(w, r, &in) {
		return
	}
	name, err := cleanLine(in.Name, 1, 100, "Your name")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	email, err := cleanEmail(in.Email)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	freq := in.Frequency
	if freq == "" {
		freq = "once"
	}
	if freq != "once" && freq != "monthly" {
		fail(w, 400, "Choose one-time or monthly giving.")
		return
	}
	if freq == "monthly" && !s.cfg.RecurringEnabled {
		fail(w, 400, "Monthly giving is not available yet. Please give once for now.")
		return
	}
	minor, err := toMinor(in.Amount)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}

	d := store.Donation{ID: newID(), Status: store.Pending, Method: in.Method, Frequency: freq, DonorName: name, Email: email,
		AmountMinor: minor, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}

	switch in.Method {
	case "mpesa":
		d.Currency = "KES"
		if in.Currency != "" && in.Currency != "KES" {
			fail(w, 400, "M-Pesa gifts are in Kenya shillings.")
			return
		}
		if minor%100 != 0 {
			fail(w, 400, "M-Pesa amounts must be whole shillings.")
			return
		}
		if k := minor / 100; k < s.cfg.MinKES || k > s.cfg.MaxKES {
			fail(w, 400, fmt.Sprintf("M-Pesa gifts must be between KES %d and KES %d.", s.cfg.MinKES, s.cfg.MaxKES))
			return
		}
		phone, err := normalisePhone(in.Phone)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		d.Phone = phone
		if s.stk == nil {
			fail(w, http.StatusServiceUnavailable, "M-Pesa giving is not available yet. Please try again soon.")
			return
		}
		s.startMpesa(w, r, d)
	case "card":
		d.Currency = "USD"
		if in.Currency != "" && in.Currency != "USD" {
			fail(w, 400, "Card and PayPal gifts are in US dollars.")
			return
		}
		if u := minor / 100; u < s.cfg.MinUSD || u > s.cfg.MaxUSD {
			fail(w, 400, fmt.Sprintf("Card gifts must be between USD %d and USD %d.", s.cfg.MinUSD, s.cfg.MaxUSD))
			return
		}
		if s.pp == nil {
			fail(w, http.StatusServiceUnavailable, "Card giving is not available yet. Please try again soon.")
			return
		}
		s.startPayPal(w, r, d)
	default:
		fail(w, 400, "Choose M-Pesa or card.")
	}
}

func (s *Server) startMpesa(w http.ResponseWriter, r *http.Request, d store.Donation) {
	if err := s.store.CreateDonation(d); err != nil {
		s.log.Error("store donation", "err", err)
		fail(w, 500, "We could not record your gift. Please try again.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	res, err := s.stk.STKPush(ctx, mpesa.STKRequest{
		Phone: d.Phone, AmountKES: d.AmountMinor / 100, Reference: "VITAMIN", Description: "Donation",
		CallbackURL: s.cfg.PublicBaseURL + "/api/mpesa/callback/" + s.cfg.MpesaCallbackSecret,
	})
	if err != nil {
		s.log.Error("mpesa stk push", "donation", d.ID, "err", err)
		s.setStatus(d.ID, store.Failed, "We could not start the M-Pesa payment. Please try again.")
		fail(w, http.StatusBadGateway, "We could not start the M-Pesa payment. Please try again.")
		return
	}
	_, _ = s.store.UpdateDonation(d.ID, func(x *store.Donation) bool {
		x.CheckoutRequestID, x.MerchantRequestID = res.CheckoutRequestID, res.MerchantRequestID
		return true
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"donationId": d.ID, "message": "Check your phone and enter your M-Pesa PIN to finish your gift."})
}

func (s *Server) startPayPal(w http.ResponseWriter, r *http.Request, d store.Donation) {
	if err := s.store.CreateDonation(d); err != nil {
		s.log.Error("store donation", "err", err)
		fail(w, 500, "We could not record your gift. Please try again.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	o, err := s.pp.CreateOrder(ctx, paypal.OrderRequest{
		DonationID: d.ID, Value: money(d.AmountMinor), Currency: "USD", Description: "Donation to Vitamin Transfer",
		ReturnURL: s.cfg.PublicBaseURL + "/api/paypal/return", CancelURL: s.cfg.PublicBaseURL + "/api/paypal/cancel",
	})
	if err != nil {
		s.log.Error("paypal create order", "donation", d.ID, "err", err)
		s.setStatus(d.ID, store.Failed, "We could not start the card payment. Please try again.")
		fail(w, http.StatusBadGateway, "We could not start the card payment. Please try again.")
		return
	}
	_, _ = s.store.UpdateDonation(d.ID, func(x *store.Donation) bool { x.PayPalOrderID = o.ID; return true })
	writeJSON(w, 200, map[string]string{"redirectUrl": o.ApproveURL})
}

// setStatus moves a pending donation to a final state. Donations that already settled are left alone.
func (s *Server) setStatus(id string, st store.Status, msg string) store.Donation {
	d, _ := s.store.UpdateDonation(id, func(x *store.Donation) bool {
		if x.Status != store.Pending {
			return false
		}
		x.Status, x.Message = st, msg
		return true
	})
	return d
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.GetDonation(r.PathValue("id"))
	if err != nil {
		fail(w, 404, "Not found.")
		return
	}
	writeJSON(w, 200, map[string]string{"status": string(d.Status), "message": d.Message})
}

func mpesaMessage(code int) (store.Status, string) {
	switch code {
	case 1032:
		return store.Cancelled, "You cancelled the payment on your phone. You have not been charged."
	case 1037:
		return store.Failed, "The M-Pesa prompt timed out. You have not been charged. Please try again."
	case 2001:
		return store.Failed, "The M-Pesa PIN was wrong. You have not been charged. Please try again."
	case 1:
		return store.Failed, "Your M-Pesa balance was not enough. You have not been charged."
	}
	return store.Failed, "The M-Pesa payment was not completed. You have not been charged."
}

// handleMpesaCallback is called by Safaricom. Daraja does not sign callbacks, so the URL carries a secret
// and we only act on CheckoutRequestIDs we issued, and only if the amount matches.
func (s *Server) handleMpesaCallback(w http.ResponseWriter, r *http.Request) {
	ack := func() { writeJSON(w, 200, map[string]any{"ResultCode": 0, "ResultDesc": "Accepted"}) }
	if s.cfg.MpesaCallbackSecret == "" || subtle.ConstantTimeCompare([]byte(r.PathValue("secret")), []byte(s.cfg.MpesaCallbackSecret)) != 1 {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	cb, err := mpesa.ParseCallback(r.Body)
	if err != nil {
		s.log.Warn("mpesa callback unreadable", "err", err)
		ack()
		return
	}
	d, err := s.store.FindByCheckoutID(cb.CheckoutRequestID)
	if err != nil {
		s.log.Warn("mpesa callback for unknown request", "checkout", cb.CheckoutRequestID)
		ack()
		return
	}
	var final store.Donation
	if cb.ResultCode == 0 {
		final, _ = s.store.UpdateDonation(d.ID, func(x *store.Donation) bool {
			if x.Status != store.Pending {
				return false // already handled: callbacks can be delivered twice
			}
			x.Receipt = cb.Receipt
			if int64(cb.AmountKES*100+0.5) == x.AmountMinor {
				x.Status = store.Paid
			} else {
				x.Status, x.Message = store.Review, "Amount received did not match the amount requested."
			}
			return true
		})
	} else {
		st, msg := mpesaMessage(cb.ResultCode)
		final = s.setStatus(d.ID, st, msg)
	}
	if d.Status == store.Pending { // only act on the first delivery
		switch final.Status {
		case store.Paid:
			go s.sendReceipt(final)
		case store.Review:
			s.log.Error("donation needs review", "donation", final.ID, "receipt", final.Receipt)
			go s.notifyAdmin("Donation needs review: "+final.ID, "M-Pesa receipt "+final.Receipt+" did not match the requested amount.")
		}
	}
	ack()
}

func (s *Server) handlePayPalReturn(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.FindByPayPalOrder(r.URL.Query().Get("token"))
	if err != nil || s.pp == nil {
		http.Redirect(w, r, "/donate/failed/", http.StatusSeeOther)
		return
	}
	if d.Status == store.Paid {
		http.Redirect(w, r, "/donate/thanks/", http.StatusSeeOther)
		return
	}
	if d.Status != store.Pending {
		http.Redirect(w, r, "/donate/failed/", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	c, err := s.pp.Capture(ctx, d.PayPalOrderID, d.ID)
	if err != nil {
		s.log.Error("paypal capture", "donation", d.ID, "err", err)
		http.Redirect(w, r, "/donate/failed/", http.StatusSeeOther)
		return
	}
	got, _ := strconv.ParseFloat(c.Value, 64)
	ok := c.Status == "COMPLETED" && c.Currency == "USD" && int64(got*100+0.5) == d.AmountMinor
	final, _ := s.store.UpdateDonation(d.ID, func(x *store.Donation) bool {
		if x.Status != store.Pending {
			return false
		}
		x.Receipt = c.CaptureID
		switch {
		case ok:
			x.Status = store.Paid
		case c.Status == "COMPLETED":
			x.Status, x.Message = store.Review, "Amount received did not match the amount requested."
		default:
			x.Status, x.Message = store.Failed, "The card payment was not completed. You have not been charged."
		}
		return true
	})
	switch final.Status {
	case store.Paid:
		go s.sendReceipt(final)
		http.Redirect(w, r, "/donate/thanks/", http.StatusSeeOther)
	case store.Review:
		s.log.Error("donation needs review", "donation", final.ID, "capture", final.Receipt)
		go s.notifyAdmin("Donation needs review: "+final.ID, "PayPal capture "+final.Receipt+" did not match the requested amount.")
		http.Redirect(w, r, "/donate/thanks/", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/donate/failed/", http.StatusSeeOther)
	}
}

func (s *Server) handlePayPalCancel(w http.ResponseWriter, r *http.Request) {
	if d, err := s.store.FindByPayPalOrder(r.URL.Query().Get("token")); err == nil {
		s.setStatus(d.ID, store.Cancelled, "You cancelled before paying. You have not been charged.")
	}
	http.Redirect(w, r, "/donate/cancelled/", http.StatusSeeOther)
}

func (s *Server) sendReceipt(d store.Donation) {
	amt := fmt.Sprintf("%s %s", d.Currency, money(d.AmountMinor))
	body := fmt.Sprintf("Dear %s,\n\nThank you for your gift of %s to Vitamin Transfer. It will help put fresh fruit in school children's hands.\n\nReference: %s\n\nWith gratitude,\nThe Vitamin Transfer team\n",
		d.DonorName, amt, d.Receipt)
	if err := s.mail.Send(d.Email, "", "Thank you for your gift to Vitamin Transfer", body); err != nil {
		s.log.Error("send receipt", "donation", d.ID, "err", err)
	}
	s.notifyAdmin("New donation: "+amt, fmt.Sprintf("%s (%s) gave %s via %s. Reference %s.", d.DonorName, d.Email, amt, d.Method, d.Receipt))
}

func (s *Server) notifyAdmin(subject, body string) {
	if s.cfg.MailTo == "" {
		return
	}
	if err := s.mail.Send(s.cfg.MailTo, "", strings.TrimSpace(subject), body); err != nil {
		s.log.Error("notify admin", "err", err)
	}
}
