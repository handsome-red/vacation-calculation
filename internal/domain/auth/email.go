package auth

import (
	"fmt"
	"regexp"
)

type Email struct {
	value string
}

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

func NewEmail(s string) (Email, error) {
	if s == "" {
		return Email{}, fmt.Errorf("email is required")
	}
	if !emailRegex.MatchString(s) {
		return Email{}, fmt.Errorf("invalid email format %q", s)
	}
	return Email{value: s}, nil
}

func (e Email) IsValid() bool {
	return emailRegex.MatchString(e.value)
}

func (e Email) Value() string {
	return e.value
}