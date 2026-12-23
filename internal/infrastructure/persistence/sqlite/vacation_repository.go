package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/jmoiron/sqlx"
)

const selectVacationColumns = `
	id, user_id, start_date, end_date, kind,
	work_year_start, work_year_end,
	status, created_at, updated_at
`

type vacationRepository struct {
	db *sqlx.DB
}

func NewVacationRepository(db *sqlx.DB) *vacationRepository {
	return &vacationRepository{
		db: db,
	}
}

const saveVacationQuery = `
	INSERT INTO vacations (
		id, user_id, start_date, end_date, kind,
		work_year_start, work_year_end,
		status, created_at, updated_at
	)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?,
			strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
			strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	ON CONFLICT (id) DO UPDATE SET
		user_id          = EXCLUDED.user_id,
		start_date       = EXCLUDED.start_date,
		end_date         = EXCLUDED.end_date,
		kind             = EXCLUDED.kind,
		work_year_start  = EXCLUDED.work_year_start,
		work_year_end    = EXCLUDED.work_year_end,
		status           = EXCLUDED.status,
		updated_at       = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
`

func saveVacationArgs(v *vacation.Vacation) []any {
	return []any{
		v.ID().String(),
		v.UserID().String(),
		v.StartDate().ISO(),
		v.EndDate().ISO(),
		string(v.Kind()),
		v.WorkYearStart().ISO(),
		v.WorkYearEnd().ISO(),
		v.Status().ISO(),
	}
}

func (r *vacationRepository) Save(ctx context.Context, v *vacation.Vacation) error {
	if _, err := r.db.ExecContext(ctx, saveVacationQuery, saveVacationArgs(v)...); err != nil {
		return fmt.Errorf("save vacation: %w", err)
	}

	return nil
}

// SaveAll сохраняет куски распределения одной транзакцией: либо все, либо ни
// одной. Все запросы идут строго через tx: единое соединение пула сделало бы
// запрос через *sql.DB внутри транзакции самозаблокировкой. Одна транзакция
// вместо N автокоммитов держит блокировку записи один раз и делает заявку
// атомарной при сбое посреди сохранения.
func (r *vacationRepository) SaveAll(ctx context.Context, vacations []*vacation.Vacation) error {
	if len(vacations) == 0 {
		return nil
	}

	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save vacations: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, v := range vacations {
		if _, err := tx.ExecContext(ctx, saveVacationQuery, saveVacationArgs(v)...); err != nil {
			return fmt.Errorf("save vacation %s: %w", v.ID().String(), err)
		}
	}
	return tx.Commit()
}

func nullableID(id *vacation.VacationID) sql.NullString {
	if id == nil || id.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: id.String(), Valid: true}
}

func (r *vacationRepository) FindByID(ctx context.Context, userID user.UserID, id vacation.VacationID) (*vacation.Vacation, error) {
	const q = `SELECT ` + selectVacationColumns + `
		FROM vacations
		WHERE user_id = ? AND id = ?
		LIMIT 1
	`

	var row vacationRow
	if err := r.db.GetContext(ctx, &row, q, userID.String(), id.String()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, vacation.ErrVacationNotFound
		}
		return nil, fmt.Errorf("find vacation by id: %w", err)
	}

	v, err := row.toDomain()
	if err != nil {
		return nil, fmt.Errorf("vacation row %q: %w", row.ID, err)
	}

	return v, nil
}

func (r *vacationRepository) Delete(ctx context.Context, userID user.UserID, id vacation.VacationID) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete vacation: %w", err)
	}
	defer tx.Rollback()

	// История переносов (vacation_transfers) удаляется каскадом.
	res, err := tx.ExecContext(ctx, `DELETE FROM vacations WHERE user_id = ? AND id = ?`, userID.String(), id.String())
	if err != nil {
		return fmt.Errorf("delete vacation: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("rows affected: %w", err)
	} else if n == 0 {
		return vacation.ErrVacationNotFound
	}
	return tx.Commit()
}

func (r *vacationRepository) FindByUserID(ctx context.Context, userID user.UserID) ([]*vacation.Vacation, error) {
	const q = `SELECT ` + selectVacationColumns + `
		FROM vacations
		WHERE user_id = ?
		ORDER BY start_date
	`

	var rows []vacationRow
	if err := r.db.SelectContext(ctx, &rows, q, userID.String()); err != nil {
		return nil, fmt.Errorf("find vacations by user: %w", err)
	}

	return rowsToDomain(rows)
}

func (r *vacationRepository) FindApprovedEndingFrom(ctx context.Context, from date.Date) ([]*vacation.Vacation, error) {
	const q = `SELECT ` + selectVacationColumns + `
		FROM vacations
		WHERE status = 'APPROVED' AND end_date >= ?
		ORDER BY user_id, start_date
	`

	var rows []vacationRow
	if err := r.db.SelectContext(ctx, &rows, q, from.ISO()); err != nil {
		return nil, fmt.Errorf("find approved vacations: %w", err)
	}

	return rowsToDomain(rows)
}

func (r *vacationRepository) FindUpcomingBids(ctx context.Context, from, to date.Date) ([]*vacation.Vacation, error) {
	const q = `SELECT ` + selectVacationColumns + `
		FROM vacations
		WHERE status = 'DRAFT'
		  AND start_date >= ?
		  AND start_date <= ?
		ORDER BY start_date ASC
	`

	var rows []vacationRow
	if err := r.db.SelectContext(ctx, &rows, q, from.ISO(), to.ISO()); err != nil {
		return nil, fmt.Errorf("find upcoming bids: %w", err)
	}

	return rowsToDomain(rows)
}

func (r *vacationRepository) FindByUserIDInRange(
	ctx context.Context,
	userID user.UserID,
	from, to date.Date,
) ([]*vacation.Vacation, error) {
	const q = `SELECT ` + selectVacationColumns + `
		FROM vacations
		WHERE user_id = ?
		  AND end_date   >= ?
		  AND start_date <= ?
		ORDER BY start_date
	`

	var rows []vacationRow
	if err := r.db.SelectContext(ctx, &rows, q,
		userID.String(),
		from.ISO(),
		to.ISO(),
	); err != nil {
		return nil, fmt.Errorf("find vacations by user in range: %w", err)
	}

	return rowsToDomain(rows)
}

func rowsToDomain(rows []vacationRow) ([]*vacation.Vacation, error) {
	result := make([]*vacation.Vacation, 0, len(rows))
	for _, row := range rows {
		v, err := row.toDomain()
		if err != nil {
			return nil, fmt.Errorf("vacation row %q: %w", row.ID, err)
		}
		result = append(result, v)
	}
	return result, nil
}
