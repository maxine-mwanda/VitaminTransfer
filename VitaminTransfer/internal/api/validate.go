package api

import (
	"errors"
	"math"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var phoneRe = regexp.MustCompile(`^254[17]\d{8}$`)

// normalisePhone accepts 07XX, 01XX, 7XX, +254..., 254... and returns 254XXXXXXXXX.
func normalisePhone(s string) (string, error) {
	s = strings.NewReplacer(" ", "", "-", "", "+", "", "(", "", ")", "").Replace(s)
	switch {
	case strings.HasPrefix(s, "0"):
		s = "254" + s[1:]
	case strings.HasPrefix(s, "7") || strings.HasPrefix(s, "1"):
		s = "254" + s
	}
	if !phoneRe.MatchString(s) {
		return "", errors.New("Enter a valid Kenyan phone number, for example 0712 345 678.")
	}
	return s, nil
}

func cleanText(s string, min, max int, label string) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < min {
		return "", errors.New(label + " is required.")
	}
	if n > max {
		return "", errors.New(label + " is too long.")
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", errors.New(label + " contains invalid characters.")
		}
	}
	return s, nil
}

func cleanLine(s string, min, max int, label string) (string, error) {
	if strings.ContainsAny(s, "\r\n") {
		return "", errors.New(label + " contains invalid characters.")
	}
	return cleanText(s, min, max, label)
}

func cleanEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 || strings.ContainsAny(s, " \r\n,;<>") {
		return "", errors.New("Enter a valid email address.")
	}
	return strings.ToLower(s), nil
}

// toMinor converts a JSON number to cents, rejecting more than two decimals, NaN and Inf.
func toMinor(amount float64) (int64, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || amount > 1e9 {
		return 0, errors.New("Enter a valid amount.")
	}
	m := amount * 100
	r := math.Round(m)
	if math.Abs(m-r) > 1e-6 {
		return 0, errors.New("Amounts can have at most two decimal places.")
	}
	return int64(r), nil
}
