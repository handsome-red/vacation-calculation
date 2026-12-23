package vacation

import (
	"sort"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
)

// RepairPiece — запись отпуска для устранения пересечений (ремонт данных,
// например после импорта из кадровой системы).
type RepairPiece struct {
	ID            string
	Kind          Kind
	Status        string
	Start         date.Date
	End           date.Date
	WorkYearStart date.Date
	CreatedAt     string
}

// RepairMove — перенос куска с пересечением на первый свободный интервал.
type RepairMove struct {
	ID       string
	Kind     Kind
	OldStart date.Date
	OldEnd   date.Date
	NewStart date.Date
	NewEnd   date.Date
}

// RepairOverlaps устраняет пересечения кусков отпусков одного сотрудника.
//
// Подвижным становится только кусок, у которого есть хотя бы один общий день
// с другим куском (артефакт импорта: кусок приказа «перезапущен» с его начала);
// куски, ни с кем не пересекающиеся, остаются на своих местах. Подвижные куски
// размещаются в порядке начала (более длинный — первым) на первый свободный
// интервал не раньше их собственной даты начала; число списываемых дней куска
// (календарные дни без праздников, ст. 120 ТК РФ) сохраняется, поэтому квоты
// рабочих лет и итоги учёта не меняются — меняется только календарное
// положение куска. Возвращает список переносов; куски, оставшиеся на месте,
// не входят.
func RepairOverlaps(pieces []RepairPiece, h Holidays) []RepairMove {
	sorted := make([]RepairPiece, 0, len(pieces))
	for _, p := range pieces {
		if p.Start.IsZero() || p.End.IsZero() || p.End.Before(p.Start) {
			continue // некорректные записи не участвуют
		}
		sorted = append(sorted, p)
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Start.ISO() != sorted[j].Start.ISO() {
			return sorted[i].Start.Before(sorted[j].Start)
		}
		// Одинаковое начало: первым размещаем более длинный кусок.
		if sorted[i].End.ISO() != sorted[j].End.ISO() {
			return sorted[i].End.After(sorted[j].End)
		}
		if sorted[i].CreatedAt != sorted[j].CreatedAt {
			return sorted[i].CreatedAt < sorted[j].CreatedAt
		}
		return sorted[i].ID < sorted[j].ID
	})

	// Подвижные — куски, имеющие общий день хотя бы с одним другим куском.
	mobile := make([]bool, len(sorted))
	for i := range sorted {
		for j := range sorted {
			if i != j && sharesDay(sorted[i].Start, sorted[i].End, sorted[j].Start, sorted[j].End) {
				mobile[i] = true
				break
			}
		}
	}

	type interval struct{ start, end date.Date }
	var placed []interval
	place := func(start, end date.Date) { placed = append(placed, interval{start, end}) }

	// Неподвижные куски фиксируются на своих местах.
	for i, p := range sorted {
		if !mobile[i] {
			place(p.Start, p.End)
		}
	}

	var moves []RepairMove
	for i, p := range sorted {
		if !mobile[i] {
			continue
		}
		charged := ChargeableDays(p.Start, p.End, h)
		length := DaysInclusive(p.Start.Time(), p.End.Time())

		newStart, newEnd := p.Start, p.End
		for attempt := 0; attempt < 1000; attempt++ {
			end := placePiece(newStart, charged, length, h)
			occupied := false
			for _, in := range placed {
				if sharesDay(newStart, end, in.start, in.end) {
					occupied = true
					break
				}
			}
			if !occupied {
				newEnd = end
				break
			}
			newStart = newStart.AddDay()
		}
		place(newStart, newEnd)

		if newStart.ISO() != p.Start.ISO() || newEnd.ISO() != p.End.ISO() {
			moves = append(moves, RepairMove{
				ID:       p.ID,
				Kind:     p.Kind,
				OldStart: p.Start,
				OldEnd:   p.End,
				NewStart: newStart,
				NewEnd:   newEnd,
			})
		}
	}
	return moves
}

// sharesDay — интервалы имеют хотя бы один общий календарный день.
func sharesDay(aStart, aEnd, bStart, bEnd date.Date) bool {
	return !aStart.After(bEnd) && !bStart.After(aEnd)
}

// placePiece подбирает конец куска, начинающегося в start, чтобы число
// списываемых дней совпало с charged; при charged <= 0 сохраняется прежняя
// календарная длина. Ограничитель — защита от бесконечного ряда праздников.
func placePiece(start date.Date, charged, calendarLength int, h Holidays) date.Date {
	if charged <= 0 {
		end := start
		for i := 1; i < calendarLength; i++ {
			end = end.AddDay()
		}
		return end
	}
	counted := 0
	d := start
	for i := 0; i < 1000; i++ {
		if !h.Has(d) {
			counted++
		}
		if counted == charged {
			return d
		}
		d = d.AddDay()
	}
	return d
}
