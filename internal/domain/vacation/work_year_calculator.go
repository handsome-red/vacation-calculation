package vacation

import (
	"fmt"
	"sort"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

type WorkYearCalculator struct{}

func NewWorkYearCalculator() WorkYearCalculator { return WorkYearCalculator{} }

type UsedVacation struct {
	Kind Kind      // base | seniority | irregular
	Days int       // календарных дней, попавших в рабочий год
	From time.Time // начало отпуска (обрезка по границам года)
	To   time.Time // конец отпуска (обрезка)
}

type UsedByKind struct {
	Base      int // суммарно календарных дней
	Seniority int
	Irregular int
	Items     []UsedVacation // для отчёта: по каждому отпуску
}

type YearStat struct {
	From      time.Time // начало рабочего года (включительно)
	To        time.Time // конец рабочего года (исключительно)
	Base      int
	Seniority int
	Irregular int
	Shifts    []Shift
	// Opening — дни, использованные до начала учёта в системе.
	Opening OpeningDays
	// Manual — конец года задан администратором.
	Manual bool
	// Stored — год сохранён в базе, его границы не пересчитываются.
	Stored bool
	// Suspended — год приостановлен декретом: с даты SuspendedAt дни не начисляются,
	// следующие рабочие годы не генерируются.
	Suspended   bool
	SuspendedAt time.Time // дата начала декрета
}

type CurrentYearInfo struct {
	Year      YearStat
	Earned    float64
	Used      int
	Remaining float64
	Today     time.Time
}

func (c WorkYearCalculator) FindYearStat(
	hiredAt time.Time,
	now time.Time,
	irregular bool,
	shifts []Shift,
	seniorityAt func(at time.Time) int,
) ([]YearStat, error) {
	return c.FindYearStatWithEnds(hiredAt, now, irregular, shifts, seniorityAt, nil, nil)
}

// FindYearStatWithEnds — рабочие годы, начавшиеся до now. Сначала идут сохранённые годы
// stored с их границами, следующие считаются от конца последнего из них. ends — концы
// следующих лет, заданные администратором: для такого года сдвиги длительность не
// меняют; конец раньше начала года не применяется.
func (c WorkYearCalculator) FindYearStatWithEnds(
	hiredAt time.Time,
	now time.Time,
	irregular bool,
	shifts []Shift,
	seniorityAt func(at time.Time) int,
	stored []WorkYear,
	ends []WorkYearEnd,
) ([]YearStat, error) {
	if !hiredAt.Before(now) {
		return nil, ErrCalcInvalidTime
	}
	if err := validateShifts(shifts); err != nil {
		return nil, fmt.Errorf("validate shifts: %w", err)
	}
	if err := ValidateWorkYears(hiredAt, stored); err != nil {
		return nil, err
	}

	lastDays := make(map[int]time.Time, len(ends))
	for _, e := range ends {
		lastDays[e.Number] = e.LastDay.Time()
	}

	year := func(from, to time.Time, manual, isStored bool) YearStat {
		return YearStat{
			From:      from,
			To:        to,
			Base:      BaseAnnualDays,
			Seniority: seniorityAt(from),
			Irregular: irregularDays(irregular),
			Shifts:    shiftsOverlapping(shifts, from, to),
			Manual:    manual,
			Stored:    isStored,
		}
	}

	result := make([]YearStat, 0, len(stored))
	cursor := hiredAt
	for _, y := range stored {
		if !cursor.Before(now) {
			return result, nil
		}
		// Границы сохранённого года не пересчитываются: он уже закончен или его
		// конец задан администратором, поэтому сдвиги задним числом его не двигают.
		yearEnd := y.End.Time().AddDate(0, 0, 1)
		result = append(result, year(cursor, yearEnd, y.Manual, true))
		cursor = yearEnd
	}

	for cursor.Before(now) {
		yearStart := cursor
		yearEnd := calcShiftedYearEnd(yearStart, shifts)

		manual := false
		if lastDay, ok := lastDays[len(result)+1]; ok && !lastDay.Before(yearStart) {
			yearEnd = lastDay.AddDate(0, 0, 1)
			manual = true
		}

		result = append(result, year(yearStart, yearEnd, manual, false))
		cursor = yearEnd
	}

	return result, nil
}

func DaysInclusive(start, end time.Time) int {
	start = start.UTC()
	end = end.UTC()
	days := int(end.Sub(start).Hours()/24) + 1
	if days < 0 {
		return 0
	}
	return days
}

func (c WorkYearCalculator) CurrentYear(stats []YearStat, now time.Time, used int) (CurrentYearInfo, error) {
	if len(stats) == 0 {
		return CurrentYearInfo{}, ErrCalcEmptyStats
	}

	current := stats[len(stats)-1]

	if now.Before(current.From) {
		return CurrentYearInfo{}, ErrCalcInvalidTime
	}

	// Приостановленный декретом год начисляет дни только до даты начала декрета:
	// отпуск по уходу в стаж рабочего года не входит.
	effective := now
	if current.Suspended && current.SuspendedAt.Before(effective) {
		effective = current.SuspendedAt
	}
	if effective.Before(current.From) {
		effective = current.From
	}

	entitlement := current.Base + current.Seniority + current.Irregular
	months := WorkedMonths(current.From, effective, shiftCoverage(current.Shifts, current.From, effective))

	earned := float64(entitlement) / 12.0 * float64(months)
	remaining := earned - float64(used)

	return CurrentYearInfo{
		Year:      current,
		Earned:    earned,
		Used:      used,
		Remaining: remaining,
		Today:     now,
	}, nil
}

// SeniorityAtFromHired — дни за выслугу лет на дату at. Начисляются только
// государственным служащим; стаж — с даты приёма плюс стаж госслужбы до приёма (priorDays).
func (c WorkYearCalculator) SeniorityAtFromHired(hiredAt time.Time, priorDays int, civilServant bool) func(at time.Time) int {
	// Виртуальная дата начала стажа с учётом дней до приёма
	effectiveStart := hiredAt.AddDate(0, 0, -priorDays)

	return func(at time.Time) int {
		if !civilServant {
			return 0
		}
		years := fullYears(effectiveStart, at)
		return seniorityForExperience(years)
	}
}

// seniorityForExperience: до года — 0, 1–5 — 1, 5–10 — 5, 10–15 — 7, от 15 — 10.
// WorkedMonths — число отработанных месяцев рабочего года с from по now включительно
// за вычетом excludedDays (исключаемые периоды). Полные календарные месяцы считаются
// от даты начала года; остаток меньше 15 дней отбрасывается, от 15 дней — округляется
// до полного месяца. Не больше 12.
func WorkedMonths(from, now time.Time, excludedDays int) int {
	end := now.AddDate(0, 0, 1-excludedDays) // первый неотработанный день
	if !end.After(from) {
		return 0
	}

	months := (end.Year()-from.Year())*12 + int(end.Month()) - int(from.Month())
	if from.AddDate(0, months, 0).After(end) {
		months--
	}
	rest := int(end.Sub(from.AddDate(0, months, 0)).Hours() / 24)
	if rest >= 15 {
		months++
	}
	return min(months, 12)
}

func seniorityForExperience(years int) int {
	switch {
	case years < 1:
		return 0
	case years < 5:
		return 1
	case years < 10:
		return 5
	case years < 15:
		return 7
	default:
		return 10
	}
}

func validateShifts(shifts []Shift) error {
	sorted := make([]Shift, len(shifts))
	copy(sorted, shifts)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].From.Before(sorted[j].From)
	})

	for i, s := range sorted {
		if s.To.Before(s.From) {
			return fmt.Errorf("shift[%d]: To (%s) раньше From (%s)", i, s.To, s.From)
		}
		if _, ok := shiftMap[s.Kind]; !ok {
			return fmt.Errorf("shift[%d]: неизвестный Kind: %s", i, s.Kind)
		}
		if i > 0 && !s.From.After(sorted[i-1].To) {
			return fmt.Errorf(
				"shift[%d] пересекается с shift[%d]: %s..%s и %s..%s",
				i-1, i,
				sorted[i-1].From, sorted[i-1].To,
				s.From, s.To,
			)
		}
	}
	return nil
}

func irregularDays(on bool) int {
	if on {
		return IrregularDays
	}
	return 0
}

type Interval struct {
	from, to time.Time
}

func AnnualEntitlement(hired user.HiredDate, irregular bool, now time.Time) int {
	total := baseAllowance() + seniorityAllowance(hired, now)
	if irregular {
		total += IrregularDays
	}
	return total
}

func shiftsOverlapping(shifts []Shift, from, to time.Time) []Shift {
	out := make([]Shift, 0)
	for _, s := range shifts {
		if s.From.Before(to) && s.To.After(from) {
			out = append(out, s)
		}
	}
	return out
}

func shiftCoverage(shift []Shift, from, to time.Time) int {
	total := 0
	for _, s := range shift {
		oStart := MaxTime(s.From, from)
		oEnd := MinTime(s.To, to)

		if oEnd.Before(oStart) {
			continue
		}
		total += DaysInclusive(oStart, oEnd)
	}
	return total
}

// UsedDaysInYear — сколько дней каждого вида списано из квоты рабочего года year.
// Учитываются все отпуска, кроме отменённых: черновик тоже резервирует дни.
func UsedDaysInYear(vacations []*Vacation, year YearStat, h Holidays) UsedByKind {
	result := UsedByKind{
		Base:      year.Opening.Base,
		Seniority: year.Opening.Seniority,
		Irregular: year.Opening.Irregular,
		Items:     make([]UsedVacation, 0, len(vacations)),
	}

	yearStart := DateOf(year.From)
	for _, v := range vacations {
		if v == nil || !v.Status().IsActive() || v.WorkYearStart() != yearStart {
			continue
		}

		days := ChargeableDays(v.StartDate(), v.EndDate(), h)
		if days <= 0 {
			continue
		}
		oStart, oEnd := v.StartDate().Time(), v.EndDate().Time()

		kind := v.Kind()

		switch kind {
		case KindBase:
			result.Base += days
		case KindSeniority:
			result.Seniority += days
		case KindIrregular:
			result.Irregular += days
		default:
			continue
		}

		result.Items = append(result.Items, UsedVacation{
			Kind: kind,
			Days: days,
			From: oStart,
			To:   oEnd,
		})
	}
	return result
}

func calcShiftedYearEnd(yearStart time.Time, shifts []Shift) time.Time {
	baseEnd := yearStart.AddDate(1, 0, 0)
	yearEnd := baseEnd
	for {
		shift := shiftDaysForYear(yearStart, yearEnd, shifts)
		newEnd := baseEnd.AddDate(0, 0, shift)
		if !newEnd.After(yearEnd) {
			return newEnd
		}
		yearEnd = newEnd
	}
}
