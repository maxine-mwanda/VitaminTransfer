package store

import "testing"

func TestPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.CreateDonation(Donation{ID: "a", Status: Pending, CheckoutRequestID: "ws1", AmountMinor: 1000})
	if isNew, _ := s.AddSubscriber("X@Y.com"); !isNew {
		t.Fatal("first subscribe should be new")
	}
	if isNew, _ := s.AddSubscriber("x@y.com"); isNew {
		t.Fatal("duplicate (case-insensitive) should not be new")
	}
	s2, err := OpenFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s2.FindByCheckoutID("ws1")
	if err != nil || d.ID != "a" {
		t.Fatalf("reload lost data: %v %+v", err, d)
	}
	if _, err := s2.FindByCheckoutID(""); err != ErrNotFound {
		t.Fatal("empty id must not match")
	}
}

func TestUpdateIsConditional(t *testing.T) {
	s, _ := OpenFile(t.TempDir())
	_ = s.CreateDonation(Donation{ID: "a", Status: Pending})
	d, _ := s.UpdateDonation("a", func(x *Donation) bool { x.Status = Paid; return true })
	if d.Status != Paid {
		t.Fatal("should be paid")
	}
	d, _ = s.UpdateDonation("a", func(x *Donation) bool { x.Status = Failed; return false })
	if d.Status != Paid {
		t.Fatal("a false return must not save")
	}
}
