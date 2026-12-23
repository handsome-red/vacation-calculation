package vacation

import (
	"testing"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

// newTestVacation — отпуск с периодом [start, end] и рабочим годом от workYearStart
// (последний день года — workYearStart плюс год минус день).
func newTestVacation(t *testing.T, uid user.UserID, kind Kind, start, end, workYearStart date.Date) *Vacation {
	t.Helper()
	period, err := NewPeriod(start, end)
	if err != nil {
		t.Fatal(err)
	}
	yearEnd := workYearStart.Time().AddDate(1, 0, -1)
	year, err := NewPeriod(workYearStart, date.New(yearEnd.Year(), yearEnd.Month(), yearEnd.Day()))
	if err != nil {
		t.Fatal(err)
	}
	v, err := NewVacation(NewVacationID(), uid, kind, period, year)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
