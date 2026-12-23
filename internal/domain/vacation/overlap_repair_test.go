package vacation

import (
	"sort"
	"testing"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
)

func rd(y, m, day int) date.Date {
	return date.New(y, time.Month(m), day)
}

// applyMoves возвращает куски после переносов.
func applyMoves(t *testing.T, pieces []RepairPiece, moves []RepairMove) []RepairPiece {
	t.Helper()
	byID := make(map[string]RepairPiece, len(pieces))
	for _, p := range pieces {
		byID[p.ID] = p
	}
	for _, m := range moves {
		p, ok := byID[m.ID]
		if !ok {
			t.Fatalf("перенос неизвестного куска %s", m.ID)
		}
		p.Start, p.End = m.NewStart, m.NewEnd
		byID[m.ID] = p
	}
	out := make([]RepairPiece, 0, len(pieces))
	for _, p := range pieces {
		out = append(out, byID[p.ID])
	}
	return out
}

// assertNoOverlaps проверяет: у отсортированных кусков нет общих дней,
// и число списываемых дней каждого куска сохранено.
func assertNoOverlaps(t *testing.T, before, after []RepairPiece, h Holidays) {
	t.Helper()
	sorted := append([]RepairPiece(nil), after...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start.Before(sorted[j].Start) })
	for i := 1; i < len(sorted); i++ {
		if !sorted[i].Start.After(sorted[i-1].End) {
			t.Fatalf("после ремонта осталось пересечение: %s — %s и %s — %s",
				sorted[i-1].Start.ISO(), sorted[i-1].End.ISO(),
				sorted[i].Start.ISO(), sorted[i].End.ISO())
		}
	}
	for _, a := range before {
		var b RepairPiece
		for _, p := range after {
			if p.ID == a.ID {
				b = p
				break
			}
		}
		if b.ID == "" {
			t.Fatalf("кусок %s потерян", a.ID)
		}
		want := ChargeableDays(a.Start, a.End, h)
		got := ChargeableDays(b.Start, b.End, h)
		if want != got {
			t.Fatalf("кусок %s: списываемые дни изменились: было %d, стало %d", a.ID, want, got)
		}
	}
}

// Сценарий Долгих В.В., приказ 26-л (02.02–15.02.2026): осн 7 + высл 4
// (РГ 2024–2025) + ндд 3 (РГ 2025–2026), ндд-кусок «перезапущен» импортом
// с начала приказа.
func TestRepairOverlapsOrder26(t *testing.T) {
	pieces := []RepairPiece{
		{ID: "base", Kind: KindBase, Status: "APPROVED",
			Start: rd(2026, 2, 2), End: rd(2026, 2, 8), WorkYearStart: rd(2024, 11, 16)},
		{ID: "sen", Kind: KindSeniority, Status: "APPROVED",
			Start: rd(2026, 2, 9), End: rd(2026, 2, 12), WorkYearStart: rd(2024, 11, 16)},
		{ID: "irr", Kind: KindIrregular, Status: "APPROVED",
			Start: rd(2026, 2, 2), End: rd(2026, 2, 4), WorkYearStart: rd(2025, 11, 16)},
	}
	moves := RepairOverlaps(pieces, Holidays{})
	if len(moves) != 1 {
		t.Fatalf("переносов: %d, ожидался 1", len(moves))
	}
	m := moves[0]
	if m.ID != "irr" {
		t.Fatalf("перенесён %s, ожидался irr", m.ID)
	}
	if m.NewStart.ISO() != "2026-02-13" || m.NewEnd.ISO() != "2026-02-15" {
		t.Fatalf("ндд-кусок перенесён на %s — %s, ожидалось 13.02–15.02", m.NewStart.ISO(), m.NewEnd.ISO())
	}
	assertNoOverlaps(t, pieces, applyMoves(t, pieces, moves), Holidays{})
}

// Куски с одинаковым началом (в т.ч. однодневные) уплотняются в цепочку:
// первым размещается более длинный кусок, остальные уходят за него.
func TestRepairOverlapsSameStartTies(t *testing.T) {
	pieces := []RepairPiece{
		{ID: "b1", Kind: KindBase, Status: "APPROVED",
			Start: rd(2026, 9, 1), End: rd(2026, 9, 1), WorkYearStart: rd(2025, 9, 1)},
		{ID: "b2", Kind: KindBase, Status: "APPROVED",
			Start: rd(2026, 9, 1), End: rd(2026, 9, 2), WorkYearStart: rd(2025, 9, 1)},
		{ID: "s1", Kind: KindSeniority, Status: "APPROVED",
			Start: rd(2026, 9, 1), End: rd(2026, 9, 1), WorkYearStart: rd(2025, 9, 1)},
	}
	moves := RepairOverlaps(pieces, Holidays{})
	if len(moves) != 2 {
		t.Fatalf("переносов: %d, ожидалось 2", len(moves))
	}
	after := applyMoves(t, pieces, moves)
	for _, p := range after {
		if p.ID == "b2" && p.Start.ISO() != "2026-09-01" {
			t.Fatalf("длинный кусок не должен был сдвигаться: %s", p.Start.ISO())
		}
	}
	assertNoOverlaps(t, pieces, after, Holidays{})
}

// Перенос через праздники сохраняет число списываемых дней,
// календарная длина куска при этом растёт.
func TestRepairOverlapsPreservesChargeableAcrossHolidays(t *testing.T) {
	h := Holidays{
		rd(2026, 3, 11): {},
		rd(2026, 3, 12): {},
	}
	pieces := []RepairPiece{
		{ID: "base", Kind: KindBase, Status: "APPROVED",
			Start: rd(2026, 3, 1), End: rd(2026, 3, 10), WorkYearStart: rd(2025, 3, 1)},
		{ID: "irr", Kind: KindIrregular, Status: "APPROVED",
			Start: rd(2026, 3, 2), End: rd(2026, 3, 4), WorkYearStart: rd(2025, 3, 1)},
	}
	moves := RepairOverlaps(pieces, h)
	if len(moves) != 1 {
		t.Fatalf("переносов: %d, ожидался 1", len(moves))
	}
	m := moves[0]
	// Кусок начинается с первого свободного дня (11.03 — праздник, день занят им).
	if m.NewStart.ISO() != "2026-03-11" {
		t.Fatalf("кусок должен начинаться с 11.03, а не %s", m.NewStart.ISO())
	}
	// Праздники 11–12.03 не списываются: 3 дня списания — 13–15.03.
	if m.NewEnd.ISO() != "2026-03-15" {
		t.Fatalf("конец с учётом праздников должен быть 15.03, а не %s", m.NewEnd.ISO())
	}
	assertNoOverlaps(t, pieces, applyMoves(t, pieces, moves), h)
}

// Непересекающийся набор не изменяется вовсе.
func TestRepairOverlapsCleanSetUntouched(t *testing.T) {
	pieces := []RepairPiece{
		{ID: "base", Kind: KindBase, Status: "APPROVED",
			Start: rd(2026, 2, 2), End: rd(2026, 2, 8), WorkYearStart: rd(2025, 11, 16)},
		{ID: "sen", Kind: KindSeniority, Status: "APPROVED",
			Start: rd(2026, 2, 9), End: rd(2026, 2, 12), WorkYearStart: rd(2025, 11, 16)},
	}
	if moves := RepairOverlaps(pieces, Holidays{}); len(moves) != 0 {
		t.Fatalf("для чистого набора переносов быть не должно, получено %d", len(moves))
	}
}

// Черновики и административные отпуска занимают дни календаря и участвуют в ремонте.
func TestRepairOverlapsIncludesDraftAndUnpaid(t *testing.T) {
	pieces := []RepairPiece{
		{ID: "base", Kind: KindBase, Status: "DRAFT",
			Start: rd(2027, 7, 1), End: rd(2027, 7, 14), WorkYearStart: rd(2026, 11, 16)},
		{ID: "unpaid", Kind: KindUnpaid, Status: "APPROVED",
			Start: rd(2027, 7, 5), End: rd(2027, 7, 6), WorkYearStart: rd(2026, 11, 16)},
	}
	moves := RepairOverlaps(pieces, Holidays{})
	if len(moves) != 1 {
		t.Fatalf("переносов: %d, ожидался 1 (unpaid вложен в черновик)", len(moves))
	}
	if moves[0].ID != "unpaid" {
		t.Fatalf("перенесён %s, ожидался unpaid", moves[0].ID)
	}
	assertNoOverlaps(t, pieces, applyMoves(t, pieces, moves), Holidays{})
}

// Куски сдвигаются только вперёд — к первому свободному дню.
func TestRepairOverlapsMovesOnlyForward(t *testing.T) {
	pieces := []RepairPiece{
		{ID: "a", Kind: KindBase, Status: "APPROVED",
			Start: rd(2026, 7, 1), End: rd(2026, 7, 10), WorkYearStart: rd(2025, 11, 16)},
		{ID: "b", Kind: KindIrregular, Status: "APPROVED",
			Start: rd(2026, 7, 2), End: rd(2026, 7, 3), WorkYearStart: rd(2025, 11, 16)},
	}
	for _, m := range RepairOverlaps(pieces, Holidays{}) {
		if m.NewStart.Before(m.OldStart) {
			t.Fatalf("кусок %s сдвинут назад: %s -> %s", m.ID, m.OldStart.ISO(), m.NewStart.ISO())
		}
	}
}

// Вложенные куски разных приказов: длинный base, внутри него base и seniority.
func TestRepairOverlapsNestedPieces(t *testing.T) {
	pieces := []RepairPiece{
		{ID: "long", Kind: KindBase, Status: "APPROVED",
			Start: rd(2024, 8, 13), End: rd(2024, 9, 12), WorkYearStart: rd(2023, 11, 16)},
		{ID: "nested-base", Kind: KindBase, Status: "APPROVED",
			Start: rd(2024, 8, 21), End: rd(2024, 8, 28), WorkYearStart: rd(2023, 11, 16)},
		{ID: "nested-sen", Kind: KindSeniority, Status: "APPROVED",
			Start: rd(2024, 8, 29), End: rd(2024, 9, 3), WorkYearStart: rd(2023, 11, 16)},
	}
	moves := RepairOverlaps(pieces, Holidays{})
	if len(moves) != 2 {
		t.Fatalf("переносов: %d, ожидалось 2", len(moves))
	}
	for _, m := range moves {
		if m.ID != "nested-base" && m.ID != "nested-sen" {
			t.Fatalf("не должен был переноситься %s", m.ID)
		}
	}
	assertNoOverlaps(t, pieces, applyMoves(t, pieces, moves), Holidays{})
}
