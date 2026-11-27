package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/jmoiron/sqlx"
)

type vacationBalanceRepository struct {
	db *sqlx.DB
}

var _ ports.VacationBalanceRepository = (*vacationBalanceRepository)(nil)

func NewVacationBalanceRepository(db *sqlx.DB) *vacationBalanceRepository {
	return &vacationBalanceRepository{db: db}
}

func (r *vacationBalanceRepository) GetByUserIDAndYearStart(
	ctx context.Context,
	userID user.UserID,
	yearStart date.Date,
) (*vacation.Balance, error) {
	var row struct {
		ID               int    `db:"id"`
		UserID           string `db:"user_id"`
		WorkYearStart    string `db:"work_year_start"`
		WorkYearEnd      string `db:"work_year_end"`
		BaseRemaining    int    `db:"base_remaining"`
		SeniorityRemaining int  `db:"seniority_remaining"`
		IrregularRemaining int  `db:"irregular_remaining"`
	}
	const q = `SELECT id, user_id, work_year_start, work_year_end,
	                   base_remaining, seniority_remaining, irregular_remaining
	            FROM vacation_balance
	            WHERE user_id = ? AND work_year_start = ?`
	if err := r.db.GetContext(ctx, &row, q, userID.String(), yearStart.ISO()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get vacation balance: %w", err)
	}

	start, err := date.ParseDate(row.WorkYearStart)
	if err != nil {
		return nil, fmt.Errorf("parse work_year_start %q: %w", row.WorkYearStart, err)
	}
	end, err := date.ParseDate(row.WorkYearEnd)
	if err != nil {
		return nil, fmt.Errorf("parse work_year_end %q: %w", row.WorkYearEnd, err)
	}

	return &vacation.Balance{
		ID:                 row.ID,
		UserID:             userID,
		WorkYearStart:      start,
		WorkYearEnd:        end,
		BaseRemaining:       row.BaseRemaining,
		SeniorityRemaining:  row.SeniorityRemaining,
		IrregularRemaining:  row.IrregularRemaining,
	}, nil
}

func (r *vacationBalanceRepository) Upsert(ctx context.Context, balance vacation.Balance) error {
	const q = `INSERT INTO vacation_balance
		(user_id, work_year_start, work_year_end, base_remaining, seniority_remaining, irregular_remaining)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, work_year_start) DO UPDATE SET
			work_year_end = excluded.work_year_end,
			base_remaining = excluded.base_remaining,
			seniority_remaining = excluded.seniority_remaining,
			irregular_remaining = excluded.irregular_remaining`
	_, err := r.db.ExecContext(ctx, q,
		balance.UserID.String(),
		balance.WorkYearStart.ISO(),
		balance.WorkYearEnd.ISO(),
		balance.BaseRemaining,
		balance.SeniorityRemaining,
		balance.IrregularRemaining,
	)
	if err != nil {
		return fmt.Errorf("upsert vacation balance: %w", err)
	}
	return nil
}

func (r *vacationBalanceRepository) ListByUserID(
	ctx context.Context,
	userID user.UserID,
) ([]vacation.Balance, error) {
	var rows []struct {
		ID                 int    `db:"id"`
		WorkYearStart      string `db:"work_year_start"`
		WorkYearEnd        string `db:"work_year_end"`
		BaseRemaining      int    `db:"base_remaining"`
		SeniorityRemaining int    `db:"seniority_remaining"`
		IrregularRemaining int    `db:"irregular_remaining"`
	}
	const q = `SELECT id, work_year_start, work_year_end,
	                   base_remaining, seniority_remaining, irregular_remaining
	            FROM vacation_balance
	            WHERE user_id = ? ORDER BY work_year_start`
	if err := r.db.SelectContext(ctx, &rows, q, userID.String()); err != nil {
		return nil, fmt.Errorf("list vacation balances: %w", err)
	}

	out := make([]vacation.Balance, 0, len(rows))
	for _, row := range rows {
		start, err := date.ParseDate(row.WorkYearStart)
		if err != nil {
			return nil, fmt.Errorf("parse work_year_start %q: %w", row.WorkYearStart, err)
		}
		end, err := date.ParseDate(row.WorkYearEnd)
		if err != nil {
			return nil, fmt.Errorf("parse work_year_end %q: %w", row.WorkYearEnd, err)
		}
		out = append(out, vacation.Balance{
			ID:                 row.ID,
			UserID:             userID,
			WorkYearStart:      start,
			WorkYearEnd:        end,
			BaseRemaining:       row.BaseRemaining,
			SeniorityRemaining:  row.SeniorityRemaining,
			IrregularRemaining:  row.IrregularRemaining,
		})
	}
	return out, nil
}

func (r *vacationBalanceRepository) DeleteByUserID(
	ctx context.Context,
	userID user.UserID,
) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM vacation_balance WHERE user_id = ?`, userID.String())
	if err != nil {
		return fmt.Errorf("delete vacation balances: %w", err)
	}
	return nil
}