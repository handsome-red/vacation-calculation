package auth

import "fmt"

const (
	StatusActive   = "active"
	StatusBlocked  = "blocked"
	StatusFired    = "fired"
	StatusDeleted  = "deleted"
)

var validStatuses = map[string]bool{
	StatusActive: true,
	StatusBlocked: true,
	StatusFired:  true,
	StatusDeleted: true,
}

type Status struct {
	value string
}

func NewStatus(s string) (Status, error) {
	if s == "" {
		return Status{}, fmt.Errorf("status is required")
	}
	s = trim(s)
	if !validStatuses[s] {
		return Status{}, fmt.Errorf("invalid status %q", s)
	}
	return Status{value: s}, nil
}

func (s Status) IsValid() bool {
	return validStatuses[s.value]
}

func (s Status) Value() string {
	return s.value
}

func (s Status) IsBlocked() bool {
	return s.value == StatusBlocked
}

// helper — используется только внутри пакета auth.
func trim(str string) string {
	r := []rune(str)
	for len(r) > 0 && r[0] <= ' ' {
		r = r[1:]
	}
	for len(r) > 0 && r[len(r)-1] <= ' ' {
		r = r[:len(r)-1]
	}
	return string(r)
}
