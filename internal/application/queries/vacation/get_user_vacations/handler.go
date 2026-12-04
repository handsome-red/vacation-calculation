package get_user_vacations

import (
	"context"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type Handler struct {
	vacationRepo    ports.VacationRepository
	openingRepo     ports.OpeningUsageRepository
	calendarDayRepo ports.CalendarDayRepository
}

func NewHandler(
	vacationRepo ports.VacationRepository,
	openingRepo ports.OpeningUsageRepository,
	calendarDayRepo ports.CalendarDayRepository,
) *Handler {
	return &Handler{
		vacationRepo:    vacationRepo,
		openingRepo:     openingRepo,
		calendarDayRepo: calendarDayRepo,
	}
}

func (h *Handler) Handle(ctx context.Context, query Query) (*Result, error) {

	userID, err := user.ParseUserID(query.UserID)
	if err != nil {
		return nil, fmt.Errorf("parse userID: %w", err)
	}

	vacations, err := h.vacationRepo.FindByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find by userID: %w", err)
	}

	var holidays vacation.Holidays
	if len(vacations) > 0 {
		minDate := vacations[0].StartDate()
		maxDate := vacations[0].EndDate()

		for _, v := range vacations[1:] {
			if v.StartDate().Before(minDate) {
				minDate = v.StartDate()
			}
			if v.EndDate().After(maxDate) {
				maxDate = v.EndDate()
			}

			exceptions, err := h.calendarDayRepo.ListInRange(ctx, minDate, maxDate)
			if err != nil {
				return nil, fmt.Errorf("list calendar days: %w", err)
			}
			holidays = vacation.HolidaysFrom(exceptions)
		}
	}

	since := vacation.DateOf(time.Now().AddDate(-3, 0, 0))
	hidden := 0

	result := make([]Vacations, 0, len(vacations))
	for _, v := range vacations {
		if !query.All && v.EndDate().Before(since) {
			hidden++
			continue
		}
		item := Vacations{
			ID:         v.ID().String(),
			Kind:       v.Kind().Label(),
			WorkYear:   v.WorkYearStart().Time().Format("02.01.2006"),
			StartDate:  v.StartDate().Time().Format("02.01.2006"),
			EndDate:    v.EndDate().Time().Format("02.01.2006"),
			TotalDays:  vacation.ChargeableDays(v.StartDate(), v.EndDate(), holidays),
			Status:     v.Status().String(),
			StatusCode: v.Status().ISO(),
			IsActive:   v.Status().IsActive(),
		}
		result = append(result, item)
	}

	opening, err := h.openingRepo.ListByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list opening usage: %w", err)
	}
	openingRows := make([]OpeningRow, 0, len(opening))
	for _, o := range opening {
		openingRows = append(openingRows, OpeningRow{
			WorkYear: fmtDate(o.WorkYearStart), Base: o.Days.Base, Irregular: o.Days.Irregular, Seniority: o.Days.Seniority,
		})
	}

	return &Result{
		Vacations: result,
		Opening:   openingRows,
		Hidden:    hidden,
	}, nil
}

func fmtDate(d date.Date) string {
	return d.Time().Format("02.01.2006")
}
