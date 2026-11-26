package vacation

import (
	"github.com/handsome-red/vacation-calculation/internal/domain/date"
)

type Period struct {
	start date.Date
	end   date.Date
}

func NewPeriod(
	start date.Date,
	end date.Date,
) (Period, error) {
	if start.After(end) {
		return Period{}, ErrEmptyDate
	}

	return Period{
		start: start,
		end:   end,
	}, nil
}

func (p Period) Start() date.Date {
	return p.start
}

func (p Period) End() date.Date {
	return p.end
}

func (p Period) IsZero() bool {
	return p.start.IsZero() && p.end.IsZero()
}
