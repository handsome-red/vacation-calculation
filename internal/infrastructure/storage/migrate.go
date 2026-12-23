package storage

import (
	"context"
	"embed"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/pressly/goose/v3" // ← этого не хватало
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func Migrate(ctx context.Context, db *sqlx.DB) error {
	goose.SetBaseFS(migrationsFS)
	goose.SetLogger(goose.NopLogger())

	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("goose dialect: %w", err)
	}

	if err := goose.UpContext(ctx, db.DB, "migrations"); err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	if err := ensureVacationsWorkYearEnd(ctx, db); err != nil {
		return err
	}
	return ensureMaternityColumns(ctx, db)
}

// ensureVacationsWorkYearEnd добавляет колонку vacations.work_year_end, если её нет:
// в рабочей базе она появлялась без миграции, а репозиторий отпусков пишет её всегда.
func ensureVacationsWorkYearEnd(ctx context.Context, db *sqlx.DB) error {
	return ensureColumn(ctx, db, "vacations", "work_year_end", "TEXT")
}

// ensureMaternityColumns добавляет колонки состояния декрета в users, если их нет:
// в рабочей базе они появлялись без миграции. Колонка is_invalid сохраняется с
// историческими данными, но больше не редактируется: заготовка писала в неё
// состояние декрета, поэтому переносим его в новые поля.
func ensureMaternityColumns(ctx context.Context, db *sqlx.DB) error {
	if err := ensureColumn(ctx, db, "users", "in_maternity", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := ensureColumn(ctx, db, "users", "maternity_start_date", "TEXT"); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET in_maternity = 1 WHERE is_invalid = 1 AND in_maternity = 0`); err != nil {
		return fmt.Errorf("backfill maternity flag: %w", err)
	}
	return nil
}

// ensureColumn добавляет колонку в таблицу, если её ещё нет (SQLite не умеет
// «ADD COLUMN IF NOT EXISTS»).
func ensureColumn(ctx context.Context, db *sqlx.DB, table, column, definition string) error {
	var columns []struct {
		Name string `db:"name"`
	}
	if err := db.SelectContext(ctx, &columns, fmt.Sprintf(`SELECT name FROM pragma_table_info('%s')`, table)); err != nil {
		return fmt.Errorf("%s columns: %w", table, err)
	}
	for _, c := range columns {
		if c.Name == column {
			return nil
		}
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition)); err != nil {
		return fmt.Errorf("add %s.%s: %w", table, column, err)
	}
	return nil
}
