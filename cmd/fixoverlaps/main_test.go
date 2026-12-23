package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/persistence/sqlite"
	"github.com/jmoiron/sqlx"
)

type nopLogger struct{}

func (nopLogger) Debug(_ context.Context, _ string, _ ...any) {}
func (nopLogger) Info(_ context.Context, _ string, _ ...any)  {}
func (nopLogger) Warn(_ context.Context, _ string, _ ...any)  {}
func (nopLogger) Error(_ context.Context, _ string, _ ...any) {}

func newTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlite.NewDB(context.Background(),
		sqlite.Config{Path: filepath.Join(t.TempDir(), "repair.db")}, nopLogger{})
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustExec(t *testing.T, db *sqlx.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

func insertVacation(t *testing.T, db *sqlx.DB, id, userID, start, end, kind, wyStart, wyEnd, status string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO vacations
		(id, user_id, start_date, end_date, kind, work_year_start, work_year_end, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, start, end, kind, wyStart, wyEnd, status)
}

// Приказ 26-л в том виде, как его создал импорт: ндд-куск «перезапущен»
// с начала приказа и пересекается с base-куском того же приказа.
func TestRepairRemovesOverlapsAndKeepsDays(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	mustExec(t, db, `INSERT INTO users
		(id, status, last_name, first_name, middle_name, birth_date, position, hired_at,
		 department_code, district_code, email, password)
		VALUES ('u-dolgih', 'active', 'Долгих', 'Владислав', 'Викторович', '1990-01-01',
		 'head_of_territorial_department', '2018-11-16', 'd1', 'kazan', 'dolgih@example.com', 'x')`)

	insertVacation(t, db, "v-base", "u-dolgih", "2026-02-02", "2026-02-08", "base", "2024-11-16", "2025-11-15", "APPROVED")
	insertVacation(t, db, "v-sen", "u-dolgih", "2026-02-09", "2026-02-12", "seniority", "2024-11-16", "2025-11-15", "APPROVED")
	insertVacation(t, db, "v-irr", "u-dolgih", "2026-02-02", "2026-02-04", "irregular", "2025-11-16", "2026-11-15", "APPROVED")

	moves, err := runRepair(ctx, db, true)
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if len(moves) != 1 {
		t.Fatalf("переносов: %d, ожидался 1", len(moves))
	}
	if moves[0].ID != "v-irr" {
		t.Fatalf("перенесён %s, ожидался v-irr", moves[0].ID)
	}
	if moves[0].NewStart.ISO() != "2026-02-13" || moves[0].NewEnd.ISO() != "2026-02-15" {
		t.Fatalf("ндд-куск перенесён на %s — %s, ожидалось 2026-02-13 — 2026-02-15",
			moves[0].NewStart.ISO(), moves[0].NewEnd.ISO())
	}

	// Пользовательская проверка пересечений после ремонта: 0 строк.
	var n int
	if err := db.GetContext(ctx, &n, "SELECT count(*) FROM ("+overlapCheckQuery+")"); err != nil {
		t.Fatalf("overlap query: %v", err)
	}
	if n != 0 {
		t.Fatalf("пересечений после ремонта: %d", n)
	}

	// Списываемые дни сохранены: base 7, seniority 4, irregular 3.
	for _, tc := range []struct {
		id   string
		want int
	}{
		{"v-base", 7}, {"v-sen", 4}, {"v-irr", 3},
	} {
		var start, end string
		if err := db.QueryRowContext(ctx,
			"select start_date, end_date from vacations where id = ?", tc.id).Scan(&start, &end); err != nil {
			t.Fatalf("кусок %s: %v", tc.id, err)
		}
		s, err := date.ParseDate(start)
		if err != nil {
			t.Fatal(err)
		}
		e, err := date.ParseDate(end)
		if err != nil {
			t.Fatal(err)
		}
		if got := vacation.ChargeableDays(s, e, vacation.Holidays{}); got != tc.want {
			t.Fatalf("кусок %s: списываемых дней %d, ожидалось %d", tc.id, got, tc.want)
		}
	}

	// Идемпотентность: повторный запуск ничего не переносит.
	moves2, err := runRepair(ctx, db, false)
	if err != nil {
		t.Fatalf("second repair: %v", err)
	}
	if len(moves2) != 0 {
		t.Fatalf("повторный ремонт нашёл %d переносов, ожидалось 0", len(moves2))
	}
}

// Отменённые записи (CANCELLED) не участвуют в ремонте и не создают пересечений.
func TestRepairIgnoresCancelled(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	mustExec(t, db, `INSERT INTO users
		(id, status, last_name, first_name, middle_name, birth_date, position, hired_at,
		 department_code, district_code, email, password)
		VALUES ('u2', 'active', 'Иванова', 'Анна', '', '1990-01-01',
		 'specialist_expert', '2020-01-01', 'd1', 'kazan', 'i@example.com', 'x')`)

	insertVacation(t, db, "c1", "u2", "2026-03-01", "2026-03-10", "base", "2025-11-16", "2026-11-15", "APPROVED")
	insertVacation(t, db, "c2", "u2", "2026-03-05", "2026-03-07", "irregular", "2025-11-16", "2026-11-15", "CANCELLED")

	moves, err := runRepair(ctx, db, false)
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if len(moves) != 0 {
		t.Fatalf("отменённые записи не должны участвовать: %d переносов", len(moves))
	}
	var n int
	if err := db.GetContext(ctx, &n, "SELECT count(*) FROM ("+overlapCheckQuery+")"); err != nil {
		t.Fatalf("overlap query: %v", err)
	}
	if n != 0 {
		t.Fatalf("пересечений: %d", n)
	}
}
