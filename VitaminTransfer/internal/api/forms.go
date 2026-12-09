package api

import (
	"fmt"
	"net/http"
	"time"

	"vitamintransfer/internal/store"
)

type contactRequest struct {
	First   string `json:"first"`
	Last    string `json:"last"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

func (s *Server) handleContact(w http.ResponseWriter, r *http.Request) {
	var in contactRequest
	if !decode(w, r, &in) {
		return
	}
	first, err := cleanLine(in.First, 1, 60, "Your first name")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	last, err := cleanLine(in.Last, 0, 60, "Your last name")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	email, err := cleanEmail(in.Email)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	phone, err := cleanLine(in.Phone, 0, 30, "Phone")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	subject, err := cleanLine(in.Subject, 0, 150, "Subject")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	body, err := cleanText(in.Message, 1, 5000, "Your message")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	name := first
	if last != "" {
		name += " " + last
	}
	m := store.Message{ID: newID(), Name: name, Email: email, Phone: phone, Subject: subject, Body: body, CreatedAt: time.Now().UTC()}
	if err := s.store.AddMessage(m); err != nil {
		s.log.Error("store message", "err", err)
		fail(w, 500, "We could not save your message. Please email us instead.")
		return
	}
	if s.cfg.MailTo != "" {
		subj := "Website message from " + name
		if subject != "" {
			subj += ": " + subject
		}
		text := fmt.Sprintf("From: %s <%s>\nPhone: %s\n\n%s\n", name, email, phone, body)
		go func() {
			if err := s.mail.Send(s.cfg.MailTo, email, subj, text); err != nil {
				s.log.Error("send contact mail", "err", err)
			}
		}()
	}
	writeJSON(w, 200, map[string]string{"message": "Thank you. We have your message and will get back to you."})
}

func (s *Server) handleNewsletter(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &in) {
		return
	}
	email, err := cleanEmail(in.Email)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if _, err := s.store.AddSubscriber(email); err != nil {
		s.log.Error("store subscriber", "err", err)
		fail(w, 500, "We could not save that. Please try again.")
		return
	}
	// Same reply whether or not the address was already subscribed.
	writeJSON(w, 200, map[string]string{"message": "You are on the list. Thank you."})
}
