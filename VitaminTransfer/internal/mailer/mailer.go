// Package mailer sends plain-text email over SMTP (STARTTLS on 587 is negotiated automatically).
package mailer

import (
	"fmt"
	"log/slog"
	"net/smtp"
	"strings"
)

type Mailer interface {
	Send(to, replyTo, subject, body string) error
}

type SMTP struct{ host, port, user, pass, from string }

func NewSMTP(host, port, user, pass, from string) *SMTP {
	return &SMTP{host, port, user, pass, from}
}

// clean strips line breaks so user input can never inject extra headers.
func clean(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

func (m *SMTP) Send(to, replyTo, subject, body string) error {
	var auth smtp.Auth
	if m.user != "" {
		auth = smtp.PlainAuth("", m.user, m.pass, m.host)
	}
	h := fmt.Sprintf("From: %s\r\nTo: %s\r\n", clean(m.from), clean(to))
	if replyTo != "" {
		h += "Reply-To: " + clean(replyTo) + "\r\n"
	}
	h += "Subject: " + clean(subject) + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n"
	return smtp.SendMail(m.host+":"+m.port, auth, clean(m.from), []string{clean(to)}, []byte(h+body))
}

// Noop is used when SMTP is not configured: it only logs that a mail would have been sent.
type Noop struct{ Log *slog.Logger }

func (n Noop) Send(to, _, subject, _ string) error {
	n.Log.Info("mail not configured, skipping", "to", to, "subject", subject)
	return nil
}
