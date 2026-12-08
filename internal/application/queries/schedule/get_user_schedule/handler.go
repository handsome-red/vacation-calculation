package get_user_schedule

import (
	"context"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type Handler struct {
	userRepo        ports.UserRepository
	vacationRepo    ports.VacationRepository
	calendarDayRepo ports.CalendarDayRepository
}

func NewHandler(
	userRepo ports.UserRepository,
	vacationRepo ports.VacationRepository,
	calendarDayRepo ports.CalendarDayRepository,
) *Handler {
	return &Handler{
		userRepo:        userRepo,
		vacationRepo:    vacationRepo,
		calendarDayRepo: calendarDayRepo,
	}
}

func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error) {

	user, err := h.userRepo.FindByID(ctx, q.UserID)
	if err != nil {
		return nil, err
	}

	year := q.Year
	if year == 0 {
		year = time.Now().Year()
	}

	from := date.New(year, time.January, 1)
	to := date.New(year, time.December, 31)

	vacations, err := h.vacationRepo.FindByUserIDInRange(ctx, q.UserID, from, to)
	if err != nil {
		return nil, err
	}

	exceptions, err := h.calendarDayRepo.ListInRange(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("list calendar days: %w", err)
	}
	holidays := vacation.HolidaysFrom(exceptions)

	position := user.Position().Title()
	fullName := user.FullName()

	result := make([]Vacations, 0, len(vacations))
	status := "Подтвержден"

	for _, v := range vacations {

		if v.Status() == "DRAFT" {
			status = "Ожидает подтверждения"
		}

		days := vacation.ChargeableDays(v.StartDate(), v.EndDate(), holidays)
		dateRange := fmt.Sprintf("%s — %s",
			v.StartDate().Time().Format("02.01.2006"),
			v.EndDate().Time().Format("02.01.2006"),
		)

		workPeriod := v.WorkYearStart().Time().Format("02.01.2006")
		if !v.WorkYearEnd().IsZero() {
			workPeriod = fmt.Sprintf("%s — %s",
				v.WorkYearStart().Time().Format("02.01.2006"),
				v.WorkYearEnd().Time().Format("02.01.2006"),
			)
		}

		row := Vacations{
			Position:   position,
			FullName:   fullName,
			WorkPeriod: workPeriod,
		}

		switch v.Kind() {
		case vacation.KindBase:
			row.Base = days
			row.BaseDate = dateRange
		case vacation.KindIrregular:
			row.Irregular = days
			row.IrregularDate = dateRange
		case vacation.KindSeniority:
			row.Seniority = days
			row.SeniorityDate = dateRange
		}

		result = append(result, row)
	}

	return &Result{
		Vacations: result,
		Status:    status,
	}, nil
}
