// Package leavecalc собирает всё, что нужно для расчёта отпусков сотрудника:
// рабочие годы (со сдвигами и выслугой), отпуска, праздники. Один источник для
// карточки, формы отпуска, оформления, графика, отчёта и уведомлений.
package leavecalc

import (
	"context"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type Service struct {
	userRepo        ports.UserRepository
	vacationRepo    ports.VacationRepository
	shiftRepo       ports.ShiftRepository
	calendarDayRepo ports.CalendarDayRepository
	openingRepo     ports.OpeningUsageRepository
	workYearRepo    ports.WorkYearRepository
	calc            vacation.WorkYearCalculator
}

func NewService(
	userRepo ports.UserRepository,
	vacationRepo ports.VacationRepository,
	shiftRepo ports.ShiftRepository,
	calendarDayRepo ports.CalendarDayRepository,
	openingRepo ports.OpeningUsageRepository,
	workYearRepo ports.WorkYearRepository,
	calc vacation.WorkYearCalculator,
) *Service {
	return &Service{userRepo: userRepo, vacationRepo: vacationRepo, shiftRepo: shiftRepo, calendarDayRepo: calendarDayRepo, openingRepo: openingRepo, workYearRepo: workYearRepo, calc: calc}
}

// Snapshot — данные сотрудника для расчётов.
type Snapshot struct {
	User      *user.User
	Vacations []*vacation.Vacation // все записи, включая отменённые и перенесённые
	Shifts    []vacation.Shift     // исключаемые периоды + утверждённые административные отпуска
	Stats     []vacation.YearStat  // рабочие годы, начавшиеся не позже until
	Holidays  vacation.Holidays    // от приёма до until или конца последнего отпуска
	calc      vacation.WorkYearCalculator
}

// Load собирает данные сотрудника u с рабочими годами до даты until включительно.
// exclude — ID отпуска, который не учитывается (например, переносимый).
func (s *Service) Load(ctx context.Context, u *user.User, until date.Date, exclude string) (*Snapshot, error) {
	vacations, err := s.vacationRepo.FindByUserID(ctx, u.ID())
	if err != nil {
		return nil, fmt.Errorf("vacations: %w", err)
	}
	if exclude != "" {
		kept := make([]*vacation.Vacation, 0, len(vacations))
		for _, v := range vacations {
			if v.ID().String() != exclude {
				kept = append(kept, v)
			}
		}
		vacations = kept
	}

	shifts, err := s.shiftRepo.ListByUser(ctx, u.ID())
	if err != nil {
		return nil, fmt.Errorf("shifts: %w", err)
	}

	shifts = vacation.WithUnpaidLeaves(shifts, vacations)

	stored, err := s.workYearRepo.ListByUser(ctx, u.ID())
	if err != nil {
		return nil, fmt.Errorf("work years: %w", err)
	}

	hiredAt := u.HiredAt().Time()
	snap := &Snapshot{User: u, Vacations: vacations, Shifts: shifts, calc: s.calc}
	stats, err := snap.Years(stored, nil, until)
	if err != nil {
		return nil, fmt.Errorf("work years: %w", err)
	}

	opening, err := s.openingRepo.ListByUser(ctx, u.ID())
	if err != nil {
		return nil, fmt.Errorf("opening usage: %w", err)
	}
	vacation.ApplyOpeningUsage(stats, opening)

	exceptions, err := s.calendarDayRepo.ListInRange(ctx, vacation.DateOf(hiredAt), vacation.HolidaysRangeEnd(vacations, until))
	if err != nil {
		return nil, fmt.Errorf("calendar days: %w", err)
	}

	snap.Stats = stats
	snap.Holidays = vacation.HolidaysFrom(exceptions)
	return snap, nil
}

// Years — рабочие годы сотрудника до даты until: сохранённые stored, затем расчётные
// с концами ends, заданными администратором. При активном декрете расчёт ограничивается
// датой начала декрета: годы после неё не генерируются, а год, в который декрет начался,
// помечается приостановленным (Suspended) — дни с этой даты не начисляются.
func (s *Snapshot) Years(stored []vacation.WorkYear, ends []vacation.WorkYearEnd, until date.Date) ([]vacation.YearStat, error) {
	hiredAt := s.User.HiredAt().Time()
	boundary := until.Time().AddDate(0, 0, 1)
	maternityStart, suspended := s.maternityBoundary(until)
	if suspended {
		boundary = maternityStart
		if !boundary.After(hiredAt) {
			// Декрет с первого дня работы: первый год создаётся и сразу приостанавливается.
			boundary = hiredAt.AddDate(0, 0, 1)
		}
	}

	stats, err := s.calc.FindYearStatWithEnds(
		hiredAt,
		boundary,
		s.User.IsIrregular(),
		s.Shifts,
		s.calc.SeniorityAtFromHired(hiredAt, s.User.ExperienceDays(), s.User.Position().IsCivilServant()),
		stored,
		ends,
	)
	if err != nil {
		return nil, err
	}

	if suspended && len(stats) > 0 {
		last := len(stats) - 1
		at := maternityStart
		if at.Before(stats[last].From) {
			at = stats[last].From
		}
		stats[last].Suspended = true
		stats[last].SuspendedAt = at
	}
	return stats, nil
}

// maternityBoundary — при активном декрете возвращает дату его начала; false — декрет
// не активен, дата начала не указана или декрет ещё не начался (дата позже until).
func (s *Snapshot) maternityBoundary(until date.Date) (time.Time, bool) {
	if !s.User.IsInMaternity() {
		return time.Time{}, false
	}
	start, ok := s.User.MaternityStartDate()
	if !ok || start.After(until.Time()) {
		return time.Time{}, false
	}
	return start, true
}

// Freeze сохраняет рабочие годы сотрудника, закончившиеся до today: после этого их
// границы не пересчитываются, например при сдвиге задним числом.
func (s *Service) Freeze(ctx context.Context, u *user.User, today date.Date) error {
	if !vacation.DateOf(u.HiredAt().Time()).Before(today) {
		return nil
	}
	snap, err := s.Load(ctx, u, today, "")
	if err != nil {
		return err
	}
	ended := EndedYears(snap.Stats, today)
	if len(ended) == 0 {
		return nil
	}
	return s.workYearRepo.Add(ctx, u.ID(), ended)
}

// EndedYears — ещё не сохранённые годы из stats, закончившиеся до today.
// Приостановленные декретом годы пропускаются: они ещё не закончились,
// их новый конец будет задан при выходе из декрета.
func EndedYears(stats []vacation.YearStat, today date.Date) []vacation.WorkYear {
	out := make([]vacation.WorkYear, 0)
	for i, y := range stats {
		if y.Stored || y.Suspended || y.To.After(today.Time()) {
			continue
		}
		out = append(out, ToWorkYear(i+1, y))
	}
	return out
}

// ToWorkYear — год number из расчёта в виде записи для сохранения.
func ToWorkYear(number int, y vacation.YearStat) vacation.WorkYear {
	return vacation.WorkYear{
		Number: number,
		Start:  vacation.DateOf(y.From),
		End:    vacation.DateOf(y.To.AddDate(0, 0, -1)),
		Manual: y.Manual,
	}
}

// Balances — остатки квот по рабочим годам на дату at (см. vacation.BuildBalances).
func (s *Snapshot) Balances(at date.Date, capEarned bool) ([]vacation.YearBalance, error) {
	return vacation.BuildBalances(s.Stats, s.Vacations, s.Holidays, at, s.calc, capEarned)
}

// PlanningBalances — остатки для планирования: включают будущие рабочие годы с
// полной нормой. В текущем году при capCurrent доступны только заработанные к at дни.
func (s *Snapshot) PlanningBalances(at, today date.Date, capCurrent bool) ([]vacation.YearBalance, error) {
	return vacation.BuildPlanningBalances(s.Stats, s.Vacations, s.Holidays, at, today, s.calc, capCurrent)
}

// YearOf — рабочий год, в который попадает дата d.
func (s *Snapshot) YearOf(d date.Date) (vacation.YearStat, bool) {
	t := d.Time()
	for _, y := range s.Stats {
		if !t.Before(y.From) && t.Before(y.To) {
			return y, true
		}
	}
	return vacation.YearStat{}, false
}

// Warnings — предупреждения по сотруднику на дату today: срок переноса
// неиспользованного отпуска, административные отпуска больше 14 дней за год и
// расхождения в учёте (списано сверх нормы).
func (s *Snapshot) Warnings(today date.Date) ([]string, error) {
	balances, err := s.Balances(today, true)
	if err != nil {
		return nil, err
	}
	messages := vacation.CarryoverMessages(balances, s.Vacations, s.Stats, s.Shifts, today)
	return append(messages, s.Discrepancies()...), nil
}

// Discrepancies — расхождения в учёте отпусков (см. vacation.Discrepancies).
func (s *Snapshot) Discrepancies() []string {
	return vacation.Discrepancies(s.Stats, s.Vacations, s.Holidays)
}
