package update_balance

import (
	"context"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/leavecalc"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type BalanceItem struct {
	YearStart string `json:"year_start"`
	Base      int    `json:"base"`
	Irregular int    `json:"irregular"`
	Seniority int    `json:"seniority"`
}

type Command struct {
	UserID   string        `json:"-"`
	Balances []BalanceItem `json:"balances"`
}

type Handler struct {
	userRepo    ports.UserRepository
	openingRepo ports.OpeningUsageRepository
	leave       *leavecalc.Service
}

func NewHandler(
	userRepo ports.UserRepository,
	openingRepo ports.OpeningUsageRepository,
	leave *leavecalc.Service,
) *Handler {
	return &Handler{
		userRepo:    userRepo,
		openingRepo: openingRepo,
		leave:       leave,
	}
}

func (h *Handler) Handle(ctx context.Context, cmd Command) error {
	userID, err := user.ParseUserID(cmd.UserID)
	if err != nil {
		return fmt.Errorf("некорректный userId: %w", err)
	}

	u, err := h.userRepo.FindByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("пользователь не найден: %w", err)
	}

	today := vacation.DateOf(time.Now())
	snap, err := h.leave.Load(ctx, u, today, "")
	if err != nil {
		return fmt.Errorf("не удалось загрузить данные отпусков: %w", err)
	}

	// Индексируем присланные изменения по дате начала рабочего года ("02.01.2006")
	updatesByStart := make(map[string]BalanceItem, len(cmd.Balances))
	for _, item := range cmd.Balances {
		if item.Base < 0 || item.Irregular < 0 || item.Seniority < 0 {
			return fmt.Errorf("остаток отпуска не может быть отрицательным")
		}
		updatesByStart[item.YearStart] = item
	}

	newUsages := make([]vacation.OpeningUsage, 0, len(snap.Stats))

	for _, s := range snap.Stats {
		startKey := s.From.Format("02.01.2006")
		opening := s.Opening

		// Если этот рабочий год редактировали на фронтенде — пересчитываем Opening
		if upd, ok := updatesByStart[startKey]; ok {
			used := vacation.UsedDaysInYear(snap.Vacations, s, snap.Holidays)

			// Восстанавливаем полную годовую квоту (так как ApplyOpeningUsage уже вычел s.Opening)
			totalBase := s.Base + s.Opening.Base
			totalIrregular := s.Irregular + s.Opening.Irregular
			totalSeniority := s.Seniority + s.Opening.Seniority

			openingBase := totalBase - used.Base - upd.Base
			openingIrregular := totalIrregular - used.Irregular - upd.Irregular
			openingSeniority := totalSeniority - used.Seniority - upd.Seniority

			if openingBase < 0 || openingIrregular < 0 || openingSeniority < 0 {
				return fmt.Errorf(
					"остаток за %s не может превышать квоту за вычетом оформленных отпусков (макс. осн.: %d, ненорм.: %d, выслуга: %d)",
					startKey,
					totalBase-used.Base,
					totalIrregular-used.Irregular,
					totalSeniority-used.Seniority,
				)
			}

			opening = vacation.OpeningDays{
				Base:      openingBase,
				Irregular: openingIrregular,
				Seniority: openingSeniority,
			}
		}


		// Сохраняем запись, если по году есть использованные до старта системы дни
		if opening.Base > 0 || opening.Irregular > 0 || opening.Seniority > 0 {
			newUsages = append(newUsages, vacation.OpeningUsage{
				WorkYearStart: vacation.DateOf(s.From),
				Days:          opening, // Если в OpeningUsage поля плоские — укажите Base: opening.Base и т.д.
			})
		}
	}

	if err := h.openingRepo.Replace(ctx, userID, newUsages); err != nil {
		return fmt.Errorf("ошибка сохранения баланса в БД: %w", err)
	}

	return nil
}
