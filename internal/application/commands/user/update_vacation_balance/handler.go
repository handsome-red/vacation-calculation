// Package update_vacation_balance — ручное изменение остатков дней отпуска администратором.
package update_vacation_balance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

// ErrInvalidInput — данные формы некорректны; текст ошибки показывается администратору.
var ErrInvalidInput = errors.New("неверные данные")

// Command — команда на обновление остатков дней отпуска рабочего года сотрудника.
type Command struct {
	UserID        string `form:"user_id"`
	WorkYearStart string `form:"work_year_start"` // YYYY-MM-DD
	BaseDays      int    `form:"base_days"`
	SeniorityDays int    `form:"seniority_days"`
	IrregularDays int    `form:"irregular_days"`
}

// Handler обновляет фактические остатки дней отпуска за рабочий год.
// Это операция «ручного вмешательства» администратора — она обходит все автоматические
// расчёты и напрямую перезаписывает значения в vacation_balance.
type Handler struct {
	balanceRepo  ports.VacationBalanceRepository
	workYearRepo ports.WorkYearRepository
	userRepo     ports.UserRepository
	logger       ports.Logger
}

func NewHandler(
	balanceRepo ports.VacationBalanceRepository,
	workYearRepo ports.WorkYearRepository,
	userRepo ports.UserRepository,
	logger ports.Logger,
) *Handler {
	return &Handler{
		balanceRepo:  balanceRepo,
		workYearRepo: workYearRepo,
		userRepo:     userRepo,
		logger:       logger,
	}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

// Handle обновляет остатки дней отпуска за указанный рабочий год.
// Если запись о балансе отсутствует — создаёт новую.
func (h *Handler) Handle(ctx context.Context, cmd Command) error {
	id, err := user.ParseUserID(cmd.UserID)
	if err != nil {
		return fmt.Errorf("%w: parse user id: %v", user.ErrUserNotFound, err)
	}

	u, err := h.userRepo.FindByID(ctx, id)
	if err != nil {
		return err
	}

	yearStart, err := date.ParseDate(cmd.WorkYearStart)
	if err != nil {
		return invalid("некорректная дата начала рабочего года %q", cmd.WorkYearStart)
	}

	// Валидация: дни не могут быть отрицательными.
	if cmd.BaseDays < 0 || cmd.SeniorityDays < 0 || cmd.IrregularDays < 0 {
		return invalid("остатки дней не могут быть отрицательными")
	}

	// Проверяем, существует ли у пользователя рабочий год с таким началом.
	stats, err := h.workYearRepo.ListByUser(ctx, id)
	if err != nil {
		return fmt.Errorf("list work years: %w", err)
	}

	found := false
	var storedEnd date.Date
	for _, wy := range stats {
		s := wy.Start
		e := wy.End
		// Год включает yearStart если start <= yearStart <= end.
		if !yearStart.Before(s) && (!e.IsZero() && !yearStart.After(e)) {
			found = true
			storedEnd = e
			break
		}
	}

	if !found {
		return invalid("рабочий год с началом %s не найден у сотрудника %s",
			yearStart.ISO(), u.Initials())
	}

	// Формируем Balance для Upsert.
	bal := vacation.Balance{
		UserID:             id,
		WorkYearStart:      yearStart,
		WorkYearEnd:        storedEnd,
		BaseRemaining:      cmd.BaseDays,
		SeniorityRemaining: cmd.SeniorityDays,
		IrregularRemaining: cmd.IrregularDays,
	}

	if err := h.balanceRepo.Upsert(ctx, bal); err != nil {
		return fmt.Errorf("upsert vacation balance: %w", err)
	}

	h.logger.Info(ctx, "vacation balance updated",
		"user_id", id.String(),
		"work_year_start", yearStart.ISO(),
		"base", cmd.BaseDays,
		"seniority", cmd.SeniorityDays,
		"irregular", cmd.IrregularDays,
	)

	return nil
}

// ViewDTO возвращает данные для отображения страницы редактирования баланса.
type ViewDTO struct {
UserID          string
UserFullName    string
WorkYearStart   string // YYYY-MM-DD
WorkYearEnd     string // YYYY-MM-DD
BaseRemaining   int
SeniorityDays   int
IrregularDays   int
CarryoverDays   int
HasRecord       bool // true, если запись о балансе уже существует в БД
Error           string // сообщение об ошибке валидации
}

// GetForEdit запрашивает текущий баланс сотрудника за рабочий год для отображения в форме.
func (h *Handler) GetForEdit(ctx context.Context, userID, workYearStart string) (*ViewDTO, error) {
	id, err := user.ParseUserID(userID)
	if err != nil {
		return nil, fmt.Errorf("%w: parse user id: %v", user.ErrUserNotFound, err)
	}

	u, err := h.userRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	ys, err := date.ParseDate(workYearStart)
	if err != nil {
		return nil, invalid("некорректная дата начала рабочего года %q", workYearStart)
	}

	// Проверяем существование рабочего года.
	stats, err := h.workYearRepo.ListByUser(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list work years: %w", err)
	}

	var storedEnd date.Date
	found := false
	for _, wy := range stats {
		s := wy.Start
		e := wy.End
		if !ys.Before(s) && (!e.IsZero() && !ys.After(e)) {
			found = true
			storedEnd = e
			break
		}
	}

	if !found {
		return nil, invalid("рабочий год с началом %s не найден у сотрудника %s",
			ys.ISO(), u.Initials())
	}

	// Получаем существующий баланс (nil если записи нет — значит авто-расчёт).
	bal, err := h.balanceRepo.GetByUserIDAndYearStart(ctx, id, ys)
	if err != nil {
		return nil, fmt.Errorf("get vacation balance: %w", err)
	}

	hasRecord := false
	baseRem := 0
	seniority := 0
	irregular := 0
	if bal != nil {
		hasRecord = true
		baseRem = bal.BaseRemaining
		seniority = bal.SeniorityRemaining
		irregular = bal.IrregularRemaining
	}

	return &ViewDTO{
		UserID:        userID,
		UserFullName:  u.LastName() + " " + u.FirstName() + " " + u.MiddleName(),
		WorkYearStart: ys.ISO(),
		WorkYearEnd:   storedEnd.Time().Format(time.DateOnly),
		BaseRemaining: baseRem,
		SeniorityDays: seniority,
		IrregularDays: irregular,
		HasRecord:     hasRecord,
	}, nil
}
