package vacation

import "fmt"

type Balance struct {
	base      int
	irregular int
	seniority int
}

func NewBalance(base, irregular, seniority int) (Balance, error) {
	if base < 0 || irregular < 0 || seniority < 0 {
		return Balance{}, fmt.Errorf(
			"%w: base=%d, irregular=%d, seniority=%d",
			ErrNegativeBalance, base, irregular, seniority,
		)
	}

	return Balance{
		base:      base,
		irregular: irregular,
		seniority: seniority,
	}, nil
}

func (b Balance) Base() int      { return b.base }
func (b Balance) Irregular() int { return b.irregular }
func (b Balance) Seniority() int { return b.seniority }
func (b Balance) Total() int     { return b.base + b.irregular + b.seniority }

func (b Balance) Deduct(kind Kind, days int) (Balance, error) {
	if days <= 0 {
		return Balance{}, ErrInvalidDaysCount
	}

	next := b

	switch kind {
	case KindBase:
		if next.base < days {
			return Balance{}, fmt.Errorf("%w: have %d, need %d", ErrInsufficientBalance, next.base, days)
		}
		next.base -= days
	case KindIrregular:
		if next.irregular < days {
			return Balance{}, fmt.Errorf("%w: have %d, need %d", ErrInsufficientBalance, next.irregular, days)
		}
		next.irregular -= days
	case KindSeniority:
		if next.seniority < days {
			return Balance{}, fmt.Errorf("%w: have %d, need %d", ErrInsufficientBalance, next.seniority, days)
		}
		next.seniority -= days
	default:
		return Balance{}, fmt.Errorf("%w: %v", ErrInvalidVacationKind, kind)
	}

	return next, nil
}
