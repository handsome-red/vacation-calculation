package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	sqlite "github.com/handsome-red/vacation-calculation/internal/infrastructure/persistence/sqlite"
)

// overlapCheckQuery — проверка пересечений: пары действующих записей одного
// сотрудника, у которых есть хотя бы один общий календарный день.
const overlapCheckQuery = `
SELECT
    u.last_name || ' ' || u.first_name || COALESCE(' ' || u.middle_name, '') AS full_name,
    v1.created_at AS created_1,
    v1.start_date || ' — ' || v1.end_date || ' (' || v1.kind || ')' AS period_1,
    v2.created_at AS created_2,
    v2.start_date || ' — ' || v2.end_date || ' (' || v2.kind || ')' AS period_2
FROM vacations v1
JOIN vacations v2
    ON v1.user_id = v2.user_id
    AND v1.id < v2.id
    AND v1.start_date <= v2.end_date
    AND v1.end_date >= v2.start_date
JOIN users u ON u.id = v1.user_id
WHERE v1.status != 'CANCELLED' AND v2.status != 'CANCELLED'
ORDER BY full_name, v1.start_date
`

// move — перенос куска конкретного сотрудника.
type move struct {
	userID string
	m      vacation.RepairMove
}

func main() {
	apply := flag.Bool("apply", false, "записать исправления в БД (по умолчанию — только отчёт)")
	dbPath := flag.String("db", "data/vacations.db", "путь к базе данных")
	flag.Parse()

	ctx := context.Background()
	db, err := sqlx.Open("sqlite", fmt.Sprintf(
		"file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", *dbPath))
	if err != nil {
		fatal("открыть БД: %v", err)
	}
	defer db.Close()

	moves, err := runRepair(ctx, db, *apply)
	if err != nil {
		fatal("%v", err)
	}

	// Верификация — пользовательский запрос пересечений должен стать пустым.
	remaining, err := countOverlapRows(ctx, db)
	if err != nil {
		fatal("проверка пересечений: %v", err)
	}
	fmt.Printf("Пересечений после ремонта: %d\n", remaining)
	if remaining > 0 {
		printOverlapRows(ctx, db)
		os.Exit(1)
	}
	if !*apply && len(moves) > 0 {
		fmt.Println("\nРежим отчёта: для записи добавьте --apply")
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// runRepair загружает действующие записи, устраняет пересечения по сотрудникам
// (vacation.RepairOverlaps) и при apply переносит куски одной транзакцией.
func runRepair(ctx context.Context, db *sqlx.DB, apply bool) ([]vacation.RepairMove, error) {
	type row struct {
		ID            string `db:"id"`
		UserID        string `db:"user_id"`
		Kind          string `db:"kind"`
		Status        string `db:"status"`
		StartDate     string `db:"start_date"`
		EndDate       string `db:"end_date"`
		WorkYearStart string `db:"work_year_start"`
		CreatedAt     string `db:"created_at"`
	}
	var rows []row
	const q = `SELECT id, user_id, kind, status, start_date, end_date, work_year_start, created_at
		FROM vacations WHERE status != 'CANCELLED' ORDER BY user_id, start_date`
	if err := db.SelectContext(ctx, &rows, q); err != nil {
		return nil, fmt.Errorf("загрузить отпуска: %w", err)
	}

	// Праздники за весь диапазон отпусков с запасом на перенос кусков вперёд.
	var minStart, maxEnd sql.NullString
	if err := db.QueryRowContext(ctx,
		`SELECT min(start_date), max(end_date) FROM vacations WHERE status != 'CANCELLED'`,
	).Scan(&minStart, &maxEnd); err != nil {
		return nil, fmt.Errorf("диапазон отпусков: %w", err)
	}
	h := vacation.Holidays{}
	if minStart.Valid && maxEnd.Valid {
		from, err := date.ParseDate(minStart.String)
		if err != nil {
			return nil, fmt.Errorf("минимальная дата %q: %w", minStart.String, err)
		}
		to, err := date.ParseDate(maxEnd.String)
		if err != nil {
			return nil, fmt.Errorf("максимальная дата %q: %w", maxEnd.String, err)
		}
		for i := 0; i < 730; i++ {
			to = to.AddDay()
		}
		exceptions, err := sqlite.NewCalendarDayRepository(db).ListInRange(ctx, from, to)
		if err != nil {
			return nil, fmt.Errorf("загрузить праздники: %w", err)
		}
		h = vacation.HolidaysFrom(exceptions)
	}

	piecesByUser := make(map[string][]vacation.RepairPiece)
	userName := make(map[string]string)
	userRows, err := db.QueryContext(ctx, `SELECT id, last_name || ' ' || first_name FROM users`)
	if err != nil {
		return nil, fmt.Errorf("загрузить сотрудников: %w", err)
	}
	for userRows.Next() {
		var id, name string
		if err := userRows.Scan(&id, &name); err != nil {
			_ = userRows.Close()
			return nil, fmt.Errorf("сотрудник: %w", err)
		}
		userName[id] = name
	}
	_ = userRows.Close()
	for _, r := range rows {
		start, err := date.ParseDate(r.StartDate)
		if err != nil {
			return nil, fmt.Errorf("кусок %s: дата начала %q: %w", r.ID, r.StartDate, err)
		}
		end, err := date.ParseDate(r.EndDate)
		if err != nil {
			return nil, fmt.Errorf("кусок %s: дата окончания %q: %w", r.ID, r.EndDate, err)
		}
		wyStart, err := date.ParseDate(r.WorkYearStart)
		if err != nil {
			return nil, fmt.Errorf("кусок %s: рабочий год %q: %w", r.ID, r.WorkYearStart, err)
		}
		piecesByUser[r.UserID] = append(piecesByUser[r.UserID], vacation.RepairPiece{
			ID: r.ID, Kind: vacation.Kind(r.Kind), Status: r.Status,
			Start: start, End: end, WorkYearStart: wyStart, CreatedAt: r.CreatedAt,
		})
	}

	var moves []move
	for uid, pieces := range piecesByUser {
		for _, m := range vacation.RepairOverlaps(pieces, h) {
			moves = append(moves, move{userID: uid, m: m})
		}
	}

	if len(moves) == 0 {
		fmt.Println("Пересечений не найдено — ремонт не требуется")
		return nil, nil
	}

	fmt.Printf("Найдено пересекающихся кусков: %d (у %d сотрудников)\n", len(moves), countUsers(moves))
	if apply {
		tx, err := db.BeginTxx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("begin: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		for _, mv := range moves {
			if _, err := tx.ExecContext(ctx,
				`UPDATE vacations SET start_date = ?, end_date = ?,
					updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
				mv.m.NewStart.ISO(), mv.m.NewEnd.ISO(), mv.m.ID); err != nil {
				return nil, fmt.Errorf("перенести кусок %s: %w", mv.m.ID, err)
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit: %w", err)
		}
	}

	for _, mv := range moves {
		fmt.Printf("  %s: %s %s — %s  →  %s — %s (списываемых дней: %d)\n",
			userName[mv.userID], mv.m.Kind.Label(),
			mv.m.OldStart.ISO(), mv.m.OldEnd.ISO(),
			mv.m.NewStart.ISO(), mv.m.NewEnd.ISO(),
			vacation.ChargeableDays(mv.m.NewStart, mv.m.NewEnd, h))
	}

	out := make([]vacation.RepairMove, 0, len(moves))
	for _, mv := range moves {
		out = append(out, mv.m)
	}
	return out, nil
}

// countOverlapRows выполняет пользовательскую проверку и возвращает число пар.
func countOverlapRows(ctx context.Context, db *sqlx.DB) (int, error) {
	var n int
	if err := db.GetContext(ctx, &n, "SELECT count(*) FROM ("+overlapCheckQuery+")"); err != nil {
		return 0, err
	}
	return n, nil
}

func printOverlapRows(ctx context.Context, db *sqlx.DB) {
	rows, err := db.Query(overlapCheckQuery)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var fullName, c1, p1, c2, p2 string
		if err := rows.Scan(&fullName, &c1, &p1, &c2, &p2); err == nil {
			fmt.Printf("  %s: %s × %s\n", fullName, p1, p2)
		}
	}
}

func countUsers(moves []move) int {
	seen := make(map[string]bool, len(moves))
	for _, mv := range moves {
		seen[mv.userID] = true
	}
	return len(seen)
}
