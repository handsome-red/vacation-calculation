package vacation

import (
	"strings"
	"testing"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

func TestScheduleParts(t *testing.T) {
	uid := user.GenerateUserID()
	mk := func(from, to time.Time, kind Kind, approve bool) *Vacation {
		v, _ := NewVacation(NewVacationID(), uid, kind, DateOf(from), DateOf(to), ymd(2026, time.March, 10), time.Now())
		if approve {
			_ = v.Approve(time.Now())
		}
		return v
	}
	d := func(m time.Month, day int) time.Time { return time.Date(2027, m, day, 0, 0, 0, 0, time.UTC) }

	vacations := []*Vacation{
		mk(d(time.June, 1), d(time.June, 10), KindBase, true),
		mk(d(time.June, 11), d(time.June, 14), KindIrregular, false), // встык — та же часть
		mk(d(time.August, 1), d(time.August, 7), KindBase, true),
		mk(d(time.September, 1), d(time.September, 20), KindUnpaid, true), // административный — не в графике
	}
	parts := ScheduleParts(vacations, 2027, Holidays{ymd(2027, time.June, 12): {}})
	if len(parts) != 2 {
		t.Fatalf("parts = %+v, want 2", parts)
	}
	if parts[0].End != ymd(2027, time.June, 14) || parts[0].Days != 13 || parts[0].Approved {
		t.Errorf("part 1 = %+v, want 01.06–14.06, 13 days (12.06 holiday), not fully approved", parts[0])
	}

	issues := ScheduleIssues(parts)
	joined := strings.Join(issues, "; ")
	if !strings.Contains(joined, "Нет части отпуска не менее 14") {
		t.Errorf("issues = %v, want missing 14-day part (13 days without holiday)", issues)
	}
	if ScheduleIssues(nil)[0] != "Отпуск в графике не запланирован" {
		t.Error("empty schedule must be reported")
	}
	if ApprovalDeadline(2027) != ymd(2026, time.December, 17) {
		t.Error("deadline for 2027 must be 17.12.2026")
	}
}

func TestScheduleParts_CrossYear(t *testing.T) {
	// Отпуск начинается в декабре 2026 и заканчивается в январе 2027.
	// При просмотре 2026 года должна появиться часть 29-31 дек (без праздников).
	// При просмотре 2027 года должна появиться часть 02-05 янв (без праздников).
	uid := user.GenerateUserID()
	mk := func(from, to time.Time, kind Kind, approve bool) *Vacation {
		v, _ := NewVacation(NewVacationID(), uid, kind, DateOf(from), DateOf(to), ymd(2026, time.March, 10), time.Now())
		if approve {
			_ = v.Approve(time.Now())
		}
		return v
	}

	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

	vacations := []*Vacation{
		mk(d(2026, time.December, 29), d(2027, time.January, 5), KindBase, true),
	}

	holidays := Holidays{} // без праздников для простоты

	// Проверяем 2026 год — должны быть дни 29-31 дек
	parts2026 := ScheduleParts(vacations, 2026, holidays)
	if len(parts2026) != 1 {
		t.Fatalf("2026 parts count = %d, want 1", len(parts2026))
	}
	if parts2026[0].Start != ymd(2026, time.December, 29) {
		t.Errorf("2026 part start = %s, want 29.12.2026", parts2026[0].Start.String())
	}
	if parts2026[0].End != ymd(2026, time.December, 31) {
		t.Errorf("2026 part end = %s, want 31.12.2026", parts2026[0].End.String())
	}
	if parts2026[0].Days != 3 {
		t.Errorf("2026 days = %d, want 3", parts2026[0].Days)
	}
	if !parts2026[0].Approved {
		t.Error("2026 part should be approved")
	}

	// Проверяем 2027 год — должна быть часть 01-05 янв
	parts2027 := ScheduleParts(vacations, 2027, holidays)
	if len(parts2027) != 1 {
		t.Fatalf("2027 parts count = %d, want 1", len(parts2027))
	}
	if parts2027[0].Start != ymd(2027, time.January, 1) {
		t.Errorf("2027 part start = %s, want 01.01.2027", parts2027[0].Start.String())
	}
	if parts2027[0].End != ymd(2027, time.January, 5) {
		t.Errorf("2027 part end = %s, want 05.01.2027", parts2027[0].End.String())
	}
	if parts2027[0].Days != 5 {
		t.Errorf("2027 days = %d, want 5", parts2027[0].Days)
	}
	if !parts2027[0].Approved {
		t.Error("2027 part should be approved")
	}
}

func TestPartOverlapsCalendarRange(t *testing.T) {
	start := ymd(2027, time.January, 1)
	end := ymd(2027, time.December, 31)

	trueCases := []struct {
		name  string
		part  SchedulePart
		desc  string
	}{
		{"before", SchedulePart{Start: ymd(2027, time.January, 1), End: ymd(2027, time.February, 28)}, "starts on jan 1"},
		{"after", SchedulePart{Start: ymd(2027, time.November, 1), End: ymd(2027, time.December, 31)}, "ends on dec 31"},
		{"cross_year", SchedulePart{Start: ymd(2026, time.December, 29), End: ymd(2027, time.January, 5)}, "crosses year boundary"},
		{"covers_full", SchedulePart{Start: ymd(2026, time.December, 25), End: ymd(2028, time.January, 5)}, "spans multiple years"},
	}
	for _, tc := range trueCases {
		if !partOverlapsCalendarRange(tc.part, start, end) {
			t.Errorf("%s: expected overlap for %s–%s", tc.desc, tc.part.Start, tc.part.End)
		}
	}

	falseCases := []SchedulePart{
		{Start: ymd(2026, time.December, 15), End: ymd(2026, time.December, 31)}, // entirely before
		{Start: ymd(2028, time.January, 1), End: ymd(2028, time.January, 15)},   // entirely after
	}
	for _, p := range falseCases {
		if partOverlapsCalendarRange(p, start, end) {
			t.Errorf("expected no overlap for %s–%s", p.Start, p.End)
		}
	}
}
