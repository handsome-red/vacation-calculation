package get_user_schedule

import (
	"github.com/handsome-red/vacation-calculation/internal/domain/auth"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

type Query struct {
	UserID user.UserID
	Year   int
	Caller auth.Caller
}

type Vacations struct {
	Position string `json:"position"`
	FullName string `json:"full_name"`

	Base     int    `json:"base"`
	BaseDate string `json:"base_date"`

	Irregular     int    `json:"irregular"`
	IrregularDate string `json:"irregular_date"`

	Seniority     int    `json:"seniority"`
	SeniorityDate string `json:"seniority_date"`

	WorkPeriod string `json:"work_period"`
}

type Result struct {
	Vacations []Vacations `json:"vacations"`
	Status    string      `json:"status"`
}
