package vacation_test

import (
	"testing"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

// CurrentYear для приостановленного декретом года начисляет дни только до даты декрета.
func TestCurrentYearSuspendedStopsAccrual(t *testing.T) {
	calc := vacation.NewWorkYearCalculator()
	year := vacation.YearStat{From: d(2026, time.March, 10), To: d(2027, time.March, 10), Base: 30}

	// Без декрета: 6 отработанных месяцев к сентябрю — 15 дней.
	info, err := calc.CurrentYear([]vacation.YearStat{year}, d(2026, time.September, 10), 0)
	if err != nil {
		t.Fatal(err)
	}
	if info.Earned != 15 {
		t.Fatalf("earned = %v, want 15", info.Earned)
	}

	// Декрет с 10 мая: начисление замирает на двух месяцах — 5 дней.
	suspended := year
	suspended.Suspended = true
	suspended.SuspendedAt = d(2026, time.May, 10)
	info, err = calc.CurrentYear([]vacation.YearStat{suspended}, d(2026, time.September, 10), 0)
	if err != nil {
		t.Fatal(err)
	}
	if info.Earned != 5 {
		t.Fatalf("earned = %v, want 5", info.Earned)
	}
}

// BuildBalances с capEarned ограничивает приостановленный год заработанным
// к дате декрета, даже если прежний конец года уже прошёл.
func TestBuildBalancesSuspendedCapsEarned(t *testing.T) {
	calc := vacation.NewWorkYearCalculator()
	year := vacation.YearStat{From: d(2026, time.March, 10), To: d(2027, time.March, 10), Base: 30}
	year.Suspended = true
	year.SuspendedAt = d(2026, time.May, 10)

	balances, err := vacation.BuildBalances([]vacation.YearStat{year}, nil, vacation.Holidays{},
		date.New(2026, time.December, 22), calc, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := balances[0].Remaining[vacation.KindBase]; got != 5 {
		t.Fatalf("remaining = %d, want 5 (заработано к дате декрета)", got)
	}
	if got := balances[0].Full[vacation.KindBase]; got != 30 {
		t.Fatalf("full = %d, want 30", got)
	}
}

// Приостановленный год не даёт предупреждений о неиспользованном отпуске:
// его конец сдвинется на выходе из декрета.
func TestCarryoverWarningsSkipSuspended(t *testing.T) {
	calc := vacation.NewWorkYearCalculator()
	year := vacation.YearStat{From: d(2025, time.March, 10), To: d(2026, time.March, 10), Base: 30}
	year.Suspended = true
	year.SuspendedAt = d(2025, time.May, 10)

	balances, err := vacation.BuildBalances([]vacation.YearStat{year}, nil, vacation.Holidays{},
		date.New(2026, time.December, 22), calc, false)
	if err != nil {
		t.Fatal(err)
	}
	if warnings := vacation.CarryoverWarnings(balances, date.New(2026, time.December, 22)); len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none for suspended year", warnings)
	}
}
