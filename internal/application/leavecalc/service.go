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
	balanceRepo     ports.VacationBalanceRepository
	calc            vacation.WorkYearCalculator
}

func NewService(
	userRepo ports.UserRepository,
	vacationRepo ports.VacationRepository,
	shiftRepo ports.ShiftRepository,
	calendarDayRepo ports.CalendarDayRepository,
	openingRepo ports.OpeningUsageRepository,
	workYearRepo ports.WorkYearRepository,
	balanceRepo ports.VacationBalanceRepository,
	calc vacation.WorkYearCalculator,
) *Service {
	return &Service{userRepo: userRepo, vacationRepo: vacationRepo, shiftRepo: shiftRepo, calendarDayRepo: calendarDayRepo, openingRepo: openingRepo, workYearRepo: workYearRepo, balanceRepo: balanceRepo, calc: calc}
}

// Snapshot — данные сотрудника для расчётов.
type Snapshot struct {
	User        *user.User
	Vacations   []*vacation.Vacation // все записи, включая отменённые и перенесённые
	Shifts      []vacation.Shift     // исключаемые периоды + утверждённые административные отпуска
	Stats       []vacation.YearStat  // рабочие годы, начавшиеся не позже until
	Holidays    vacation.Holidays    // от приёма до until или конца последнего отпуска
	balanceRepo ports.VacationBalanceRepository
	calc        vacation.WorkYearCalculator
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
	snap := &Snapshot{User: u, Vacations: vacations, Shifts: shifts, calc: s.calc, balanceRepo: s.balanceRepo}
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
// с концами ends, заданными администратором.
func (s *Snapshot) Years(stored []vacation.WorkYear, ends []vacation.WorkYearEnd, until date.Date) ([]vacation.YearStat, error) {
	hiredAt := s.User.HiredAt().Time()
	return s.calc.FindYearStatWithEnds(
		hiredAt,
		until.Time().AddDate(0, 0, 1),
		s.User.IsIrregular(),
		s.Shifts,
		s.calc.SeniorityAtFromHired(hiredAt, s.User.ExperienceDays(), s.User.Position().IsCivilServant()),
		stored,
		ends,
	)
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
func EndedYears(stats []vacation.YearStat, today date.Date) []vacation.WorkYear {
	out := make([]vacation.WorkYear, 0)
	for i, y := range stats {
		if y.Stored || y.To.After(today.Time()) {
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
// Приоритет: persistent баланс из базы данных → fallback на legacy расчёт.
func (s *Snapshot) Balances(at date.Date, capEarned bool) ([]vacation.YearBalance, error) {
	if s.balanceRepo == nil {
		return vacation.BuildBalances(s.Stats, s.Vacations, s.Holidays, at, s.calc, capEarned)
	}

	ctx := context.Background()

	// 1. Получаем все persistent балансы из БД.
	dbBalancesByYearStart := make(map[string]*vacation.Balance, len(s.Stats))
	for _, stat := range s.Stats {
		bal, err := s.balanceRepo.GetByUserIDAndYearStart(ctx, s.User.ID(), vacation.DateOf(stat.From))
		if err != nil {
			return nil, fmt.Errorf("get balance for year %s: %w", stat.From.Format("02.01.2006"), err)
		}
		if bal != nil {
			dbBalancesByYearStart[vacation.DateOf(stat.From).ISO()] = bal
		}
	}

	hasAnyDBBalance := false
	for _, dbBal := range dbBalancesByYearStart {
		if dbBal.Total() > 0 || dbBal.BaseRemaining > 0 || dbBal.SeniorityRemaining > 0 || dbBal.IrregularRemaining > 0 {
			hasAnyDBBalance = true
			break
		}
	}

	// 2. Проверяем, есть ли хотя бы один не-persistent год.
	allHaveDB := true
	for _, stat := range s.Stats {
		key := vacation.DateOf(stat.From).ISO()
		bal, ok := dbBalancesByYearStart[key]
		if !ok || bal.Total() == 0 && bal.BaseRemaining == 0 && bal.SeniorityRemaining == 0 && bal.IrregularRemaining == 0 {
			allHaveDB = false
			break
		}
	}

	// 3. Если есть все балансы в БД и они ненулевые, используем только DB.
	if allHaveDB && hasAnyDBBalance {
		result := make([]vacation.YearBalance, 0, len(s.Stats))
		for _, stat := range s.Stats {
			if at.Time().Before(stat.From) {
				continue
			}
			key := vacation.DateOf(stat.From).ISO()
			dbBal, ok := dbBalancesByYearStart[key]
			if !ok {
				continue
			}
			remaining := map[vacation.Kind]int{
				vacation.KindBase:      dbBal.BaseRemaining,
				vacation.KindIrregular: dbBal.IrregularRemaining,
				vacation.KindSeniority: dbBal.SeniorityRemaining,
			}
			full := make(map[vacation.Kind]int, len(remaining))
			for k, n := range remaining {
				full[k] = n
			}
			result = append(result, vacation.YearBalance{
				Year:      stat,
				Remaining: remaining,
				Full:      full,
			})
		}
		return result, nil
	}

	// 4. Fallback: смешанный режим. Для годов без DB баланса используем legacy расчёт.
	legacy, err := vacation.BuildBalances(s.Stats, s.Vacations, s.Holidays, at, s.calc, capEarned)
	if err != nil {
		return nil, err
	}

	result := make([]vacation.YearBalance, 0, len(legacy))
	for _, lb := range legacy {
		key := vacation.DateOf(lb.Year.From).ISO()
		dbBal, hasDB := dbBalancesByYearStart[key]
		if hasDB && dbBal != nil && dbBal.Total() > 0 {
			// Используем persistent баланс вместо legacy.
			remaining := map[vacation.Kind]int{
				vacation.KindBase:      dbBal.BaseRemaining,
				vacation.KindIrregular: dbBal.IrregularRemaining,
				vacation.KindSeniority: dbBal.SeniorityRemaining,
			}
			full := make(map[vacation.Kind]int, len(remaining))
			for k, n := range remaining {
				full[k] = n
			}
			result = append(result, vacation.YearBalance{
				Year:      lb.Year,
				Remaining: remaining,
				Full:      full,
			})
		} else {
			result = append(result, lb)
		}
	}

	return result, nil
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
	return vacation.Discrepancies(s.Stats, s.Vacations, s.Holidays, vacation.DateOf(time.Now()))
}
