package leavecalc

import (
	"testing"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func testUser(t *testing.T, hiredISO string, inMaternity bool, maternityStart *time.Time) *user.User {
	t.Helper()
	hired, err := user.NewHiredDate(hiredISO)
	if err != nil {
		t.Fatal(err)
	}
	return user.ReconstructUser(user.UserParams{
		HiredAt:        hired,
		InMaternity:    inMaternity,
		MaternityStart: maternityStart,
	})
}

// Декрет ограничивает расчёт сверху датой начала: годы после неё не генерируются,
// год с датой декрета приостанавливается.
func TestYearsSuspendedByMaternity(t *testing.T) {
	ms := d(2026, time.June, 15)
	snap := &Snapshot{User: testUser(t, "2020-01-01", true, &ms), calc: vacation.NewWorkYearCalculator()}

	stats, err := snap.Years(nil, nil, vacation.DateOf(d(2026, time.December, 22)))
	if err != nil {
		t.Fatal(err)
	}
	// Годы 2020–2026: последний содержит дату декрета и приостановлен.
	if len(stats) != 7 {
		t.Fatalf("stats = %d years, want 7", len(stats))
	}
	last := stats[len(stats)-1]
	if !last.Suspended || !last.SuspendedAt.Equal(ms) {
		t.Fatalf("last year suspended = %v at %v, want true at %v", last.Suspended, last.SuspendedAt, ms)
	}
	// Конец последнего года — обычный расчётный, годы после 15.06.2026 не генерируются.
	if !last.To.Equal(d(2027, time.January, 1)) {
		t.Fatalf("last year To = %v, want 2027-01-01", last.To)
	}
	for i, y := range stats[:len(stats)-1] {
		if y.Suspended {
			t.Fatalf("year %d must not be suspended", i+1)
		}
	}
}

// Декрет с датой в будущем пока не ограничивает расчёт.
func TestYearsFutureMaternityNotSuspended(t *testing.T) {
	ms := d(2027, time.March, 1)
	snap := &Snapshot{User: testUser(t, "2020-01-01", true, &ms), calc: vacation.NewWorkYearCalculator()}

	stats, err := snap.Years(nil, nil, vacation.DateOf(d(2026, time.December, 22)))
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 7 {
		t.Fatalf("stats = %d years, want 7", len(stats))
	}
	if last := stats[len(stats)-1]; last.Suspended {
		t.Fatal("future maternity must not suspend the current year")
	}
}

// Декрет с первого дня работы: создаётся один год, приостановленный с нулевым начислением.
func TestYearsMaternityFromHireDate(t *testing.T) {
	ms := d(2020, time.January, 1)
	snap := &Snapshot{User: testUser(t, "2020-01-01", true, &ms), calc: vacation.NewWorkYearCalculator()}

	stats, err := snap.Years(nil, nil, vacation.DateOf(d(2026, time.December, 22)))
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 {
		t.Fatalf("stats = %d years, want 1", len(stats))
	}
	first := stats[0]
	if !first.Suspended || !first.SuspendedAt.Equal(first.From) {
		t.Fatalf("first year suspended = %v at %v, want true at %v", first.Suspended, first.SuspendedAt, first.From)
	}
	if _, err := vacation.NewWorkYearCalculator().CurrentYear(stats, d(2026, time.December, 22), 0); err != nil {
		t.Fatalf("current year: %v", err)
	}
}
