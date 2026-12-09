// infrastructure/persistence/sqlite/shift_repository.go
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/jmoiron/sqlx"
)

type shiftRepository struct {
	db *sqlx.DB
}

func NewShiftRepository(db *sqlx.DB) ports.ShiftRepository {
	return &shiftRepository{db: db}
}

var _ ports.ShiftRepository = (*shiftRepository)(nil)

func (r *shiftRepository) ListByUser(ctx context.Context, userID user.UserID) ([]vacation.Shift, error) {
	const q = `
		SELECT kind, date_from, date_to
		FROM shifts
		WHERE user_id = ?
		ORDER BY date_from
	`

	var rows []struct {
		Kind     string         `db:"kind"`
		DateFrom string         `db:"date_from"`
		DateTo   sql.NullString `db:"date_to"`
	}

	if err := r.db.SelectContext(ctx, &rows, q, userID.String()); err != nil {
		return nil, fmt.Errorf("list shifts: %w", err)
	}

	result := make([]vacation.Shift, 0, len(rows))
	for _, row := range rows {
		from, err := time.Parse("2006-01-02", row.DateFrom)
		if err != nil {
			return nil, fmt.Errorf("invalid date_from %q: %w", row.DateFrom, err)
		}

		var to time.Time
		if row.DateTo.Valid && row.DateTo.String != "" {
			to, err = time.Parse("2006-01-02", row.DateTo.String)
			if err != nil {
				return nil, fmt.Errorf("invalid date_to %q: %w", row.DateTo.String, err)
			}
		}

		result = append(result, vacation.Shift{
			Kind: vacation.ShiftKind(row.Kind),
			From: from,
			To:   to, // если date_to IS NULL в БД, здесь будет time.Time{} (IsZero() == true)
		})
	}
	return result, nil
}

func (r *shiftRepository) Save(ctx context.Context, userID user.UserID, shift vacation.Shift) error {
	const q = `
		INSERT INTO shifts (user_id, kind, date_from, date_to)
		VALUES (?, ?, ?, ?)
	`

	var dateTo sql.NullString
	if !shift.To.IsZero() {
		dateTo = sql.NullString{String: shift.To.Format(time.DateOnly), Valid: true}
	}

	_, err := r.db.ExecContext(ctx, q,
		userID.String(),
		string(shift.Kind),
		shift.From.Format(time.DateOnly),
		dateTo,
	)
	if err != nil {
		return fmt.Errorf("shiftRepository.Save: %w", err)
	}
	return nil
}

// В SQLite-репозитории:
func (r *shiftRepository) CloseActiveMaternity(ctx context.Context, userID user.UserID, returnDate time.Time) error {
	// Последний день декрета = день перед выходом на работу
	lastLeaveDay := returnDate.AddDate(0, 0, -1).Format("2006-01-02")
	retStr := returnDate.Format("2006-01-02")

	res, err := r.db.ExecContext(ctx, `
		UPDATE shifts
		SET date_to = ?
		WHERE user_id = ?
		  AND kind = 'parental_leave'
		  AND date_from < ?
		  AND (date_to IS NULL OR date_to >= ?)
	`, lastLeaveDay, userID.String(), retStr, retStr)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return fmt.Errorf("активный декрет на дату %s не найден", retStr)
	}
	return nil
}

