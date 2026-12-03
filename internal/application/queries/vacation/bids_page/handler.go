package bids_page

import (
	"context"

	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
)

type Handler struct {
	userRepo ports.UserRepository
	vacationRepo ports.VacationRepository
}

func NewHandler(
	userRepo ports.UserRepository,
	vacationRepo ports.VacationRepository,
) *Handler {
	return &Handler{
		userRepo:     userRepo,
		vacationRepo: vacationRepo,
	}
}

func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error) {
	q.

	return &Result{
		Bids: []Bids{
			{
				FirstName:     "Test",
				SecondName:    "Test",
				Patronymic:    "Test",
				Position:      "Director",
				VacationStart: "01.01.2023",
			},
			{
				FirstName:     "Ivan",
				SecondName:    "Ivan",
				Patronymic:    "Ivan",
				Position:      "Employee",
				VacationStart: "02.01.2023",
			},
		},
	}, nil
}