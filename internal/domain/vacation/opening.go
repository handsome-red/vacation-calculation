package vacation

import (
	"fmt"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

// OpeningDays — дни рабочего года, использованные до начала учёта в системе.
type OpeningDays struct {
	Base      int
	Irregular int
	Seniority int
}

// OpeningUsage — использованные дни по рабочему году. Даты таких отпусков неизвестны,
// поэтому они уменьшают остаток квоты, но не занимают дни календаря.
type OpeningUsage struct {
	WorkYearStart date.Date
	Days          OpeningDays
}

// ApplyOpeningUsage проставляет использованные дни рабочим годам с тем же началом.
func ApplyOpeningUsage(stats []YearStat, usages []OpeningUsage) {
	byYear := make(map[date.Date]OpeningDays, len(usages))
	for _, u := range usages {
		byYear[u.WorkYearStart] = u.Days
	}
	for i := range stats {
		stats[i].Opening = byYear[DateOf(stats[i].From)]
	}
}

// Balance — фактический остаток дней отпуска за рабочий год, сохранённый в базе данных.
// Позволяет не заполнять все рабочие годы от найма — только те, где остались
// неотгулянные дни. Если записи в БД нет, остаток считается автоматически:
// норма (base+seniority+irregular) − Opening − UsedVacations.
type Balance struct {
	ID                 int // уникальный идентификатор записи (нулевой для unsaved)
	UserID             user.UserID
	WorkYearStart      date.Date // начало рабочего года, совпадает с YearStat.From
	WorkYearEnd        date.Date // конец рабочего года (последний день, включительно)
	BaseRemaining       int // осталось базового отпуска
	SeniorityRemaining  int // осталось отпуска за выслугу лет
	IrregularRemaining  int // осталось за ненормированный день
}

// Total возвращает суммарный остаток по всем видам отпуска.
func (b Balance) Total() int {
	return b.BaseRemaining + b.SeniorityRemaining + b.IrregularRemaining
}

// Spend уменьшает остаток по виду отпуска на указанное количество дней.
// Возвращает ошибку, если остаток недостаточен.
func (b *Balance) Spend(kind Kind, days int) error {
	if days <= 0 {
		return fmt.Errorf("vacation.Balance: spend days must be positive")
	}
	switch kind {
	case KindBase:
		if b.BaseRemaining < days {
			return fmt.Errorf("vacation.Balance: not enough base_remaining: need %d, have %d", days, b.BaseRemaining)
		}
		b.BaseRemaining -= days
	case KindSeniority:
		if b.SeniorityRemaining < days {
			return fmt.Errorf("vacation.Balance: not enough seniority_remaining: need %d, have %d", days, b.SeniorityRemaining)
		}
		b.SeniorityRemaining -= days
	case KindIrregular:
		if b.IrregularRemaining < days {
			return fmt.Errorf("vacation.Balance: not enough irregular_remaining: need %d, have %d", days, b.IrregularRemaining)
		}
		b.IrregularRemaining -= days
	default:
		return fmt.Errorf("vacation.Balance: unknown kind %s", kind)
	}
	return nil
}

// CanSpend проверяет, достаточно ли дней для списания, но не списывает их.
func (b Balance) CanSpend(kind Kind, days int) bool {
	if days <= 0 {
		return true
	}
	switch kind {
	case KindBase:
		return b.BaseRemaining >= days
	case KindSeniority:
		return b.SeniorityRemaining >= days
	case KindIrregular:
		return b.IrregularRemaining >= days
	default:
		return false
	}
}

// TransferBetweenKinds переносит дни между видами отпусков внутри одного года.
// Списывает days из fromKind и добавляет к toKind.
func (b *Balance) TransferBetweenKinds(fromKind, toKind Kind, days int) error {
	if days <= 0 {
		return fmt.Errorf("vacation.Balance: transfer days must be positive")
	}
	if fromKind == toKind {
		return fmt.Errorf("vacation.Balance: cannot transfer between same kinds")
	}
	var balance int
	switch fromKind {
	case KindBase:
		balance = b.BaseRemaining
	case KindSeniority:
		balance = b.SeniorityRemaining
	case KindIrregular:
		balance = b.IrregularRemaining
	}
	if balance < days {
		return fmt.Errorf("vacation.Balance: insufficient %s for transfer: need %d, have %d", fromKind.Label(), days, balance)
	}
	// Сначала списываем
	switch fromKind {
	case KindBase:
		b.BaseRemaining -= days
	case KindSeniority:
		b.SeniorityRemaining -= days
	case KindIrregular:
		b.IrregularRemaining -= days
	}
	// Потом добавляем к целевому виду
	switch toKind {
	case KindBase:
		b.BaseRemaining += days
	case KindSeniority:
		b.SeniorityRemaining += days
	case KindIrregular:
		b.IrregularRemaining += days
	}
	return nil
}
