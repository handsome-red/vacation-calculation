package get_balance

import (
	"context"

	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

type Handler struct {
	vacationRepo ports.VacationRepository
}

func NewHandler() *Handler {
	return &Handler{}
}

// MOCK
func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error){
	_, err := user.ParseUserID(q.UserID)
	if err != nil {
		return nil, err
	}

		return &Result{
		Balances: []YearBalance{
			{
				YearStart: "01.03.2025",
				YearEnd:   "28.02.2026",
				Base:      14,
				Irregular: 3,
				Seniority: 5,
			},
			{
				YearStart: "01.03.2026",
				YearEnd:   "28.02.2027",
				Base:      28,
				Irregular: 3,
				Seniority: 7,
			},
		},
	}, nil

}