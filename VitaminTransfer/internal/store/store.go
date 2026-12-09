// Package store keeps donations, contact messages and newsletter subscribers.
// FileStore is a mutex-guarded JSON file with atomic writes: fine for a small NGO's volume.
// The Store interface lets you swap in PostgreSQL later without touching the handlers.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	Pending   Status = "pending"
	Paid      Status = "paid"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
	Review    Status = "review" // money arrived but did not match what we expected: check by hand
)

type Donation struct {
	ID                string    `json:"id"`
	Status            Status    `json:"status"`
	Method            string    `json:"method"` // mpesa | card
	Currency          string    `json:"currency"`
	AmountMinor       int64     `json:"amountMinor"` // cents; KES is always whole shillings (multiple of 100)
	Frequency         string    `json:"frequency"`
	DonorName         string    `json:"donorName"`
	Email             string    `json:"email"`
	Phone             string    `json:"phone,omitempty"`
	CheckoutRequestID string    `json:"checkoutRequestId,omitempty"`
	MerchantRequestID string    `json:"merchantRequestId,omitempty"`
	PayPalOrderID     string    `json:"paypalOrderId,omitempty"`
	Receipt           string    `json:"receipt,omitempty"` // M-Pesa receipt or PayPal capture id
	Message           string    `json:"message,omitempty"` // friendly reason when not paid
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type Message struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Phone     string    `json:"phone,omitempty"`
	Subject   string    `json:"subject,omitempty"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

var ErrNotFound = errors.New("not found")

type Store interface {
	CreateDonation(d Donation) error
	GetDonation(id string) (Donation, error)
	FindByCheckoutID(id string) (Donation, error)
	FindByPayPalOrder(id string) (Donation, error)
	// UpdateDonation applies fn under the store lock. If fn returns false nothing is saved.
	UpdateDonation(id string, fn func(*Donation) bool) (Donation, error)
	AddMessage(m Message) error
	AddSubscriber(email string) (isNew bool, err error)
}

type data struct {
	Donations   map[string]Donation  `json:"donations"`
	Messages    []Message            `json:"messages"`
	Subscribers map[string]time.Time `json:"subscribers"`
}

type FileStore struct {
	mu   sync.Mutex
	path string
	d    data
}

func OpenFile(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	s := &FileStore{path: filepath.Join(dir, "store.json"), d: data{Donations: map[string]Donation{}, Subscribers: map[string]time.Time{}}}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.d); err != nil {
			return nil, err
		}
		if s.d.Donations == nil {
			s.d.Donations = map[string]Donation{}
		}
		if s.d.Subscribers == nil {
			s.d.Subscribers = map[string]time.Time{}
		}
	}
	return s, nil
}

// save must be called with s.mu held.
func (s *FileStore) save() error {
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *FileStore) CreateDonation(d Donation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Donations[d.ID] = d
	return s.save()
}

func (s *FileStore) GetDonation(id string) (Donation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.d.Donations[id]
	if !ok {
		return Donation{}, ErrNotFound
	}
	return d, nil
}

func (s *FileStore) find(match func(Donation) bool) (Donation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.d.Donations {
		if match(d) {
			return d, nil
		}
	}
	return Donation{}, ErrNotFound
}

func (s *FileStore) FindByCheckoutID(id string) (Donation, error) {
	if id == "" {
		return Donation{}, ErrNotFound
	}
	return s.find(func(d Donation) bool { return d.CheckoutRequestID == id })
}

func (s *FileStore) FindByPayPalOrder(id string) (Donation, error) {
	if id == "" {
		return Donation{}, ErrNotFound
	}
	return s.find(func(d Donation) bool { return d.PayPalOrderID == id })
}

func (s *FileStore) UpdateDonation(id string, fn func(*Donation) bool) (Donation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.d.Donations[id]
	if !ok {
		return Donation{}, ErrNotFound
	}
	updated := d
	if !fn(&updated) {
		return d, nil // return what is actually stored, not a half-edited copy
	}
	updated.UpdatedAt = time.Now().UTC()
	s.d.Donations[id] = updated
	return updated, s.save()
}

func (s *FileStore) AddMessage(m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Messages = append(s.d.Messages, m)
	return s.save()
}

func (s *FileStore) AddSubscriber(email string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.d.Subscribers[email]; ok {
		return false, nil
	}
	s.d.Subscribers[email] = time.Now().UTC()
	return true, s.save()
}
