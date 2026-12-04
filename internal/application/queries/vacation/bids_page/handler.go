package bids_page

import (
	"context"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
)

const upcomingDaysWindow = 28

type Handler struct {
	userRepo     ports.UserRepository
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
	var now date.Date
	var err error

	if q.Now == "" {
		t := time.Now()
		now = date.New(t.Year(), t.Month(), t.Day())
	} else {
		now, err = date.ParseDate(q.Now)
		if err != nil {
			return nil, err
		}
	}

	toTime := now.Time().AddDate(0, 0, upcomingDaysWindow)
	to := date.New(toTime.Year(), toTime.Month(), toTime.Day())

	vacations, err := h.vacationRepo.FindUpcomingBids(ctx, now, to)
	if err != nil {
		return nil, err
	}

	result := make([]Bids, 0, len(vacations))
	for _, v := range vacations {
		user, err := h.userRepo.FindByID(ctx, v.UserID())
		if err != nil {
			return nil, err
		}

		daysLeft := int(v.StartDate().Time().Sub(now.Time()).Hours() / 24)

		result = append(result, Bids{
			ID:            v.ID().String(),
			UserID:        user.ID().String(),
			FirstName:     user.FirstName(),
			SecondName:    user.LastName(),
			Patronymic:    user.MiddleName(),
			Position:      user.Position().Title(),
			VacationStart: v.StartDate().String(),
			DaysLeft:      daysLeft,
		})
	}

	return &Result{result}, nil
}
