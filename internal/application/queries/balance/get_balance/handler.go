package get_balance

import (
	"context"
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/leavecalc"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type Handler struct {
	userRepo ports.UserRepository
	leave    *leavecalc.Service
}

func NewHandler(userRepo ports.UserRepository, leave *leavecalc.Service) *Handler {
	return &Handler{
		userRepo: userRepo,
		leave:    leave,
	}
}

func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error) {
	userID, err := user.ParseUserID(q.UserID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	u, err := h.userRepo.FindByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to find user: %w", err)
	}

	today := vacation.DateOf(time.Now())
	snap, err := h.leave.Load(ctx, u, today, "")
	if err != nil {
		return nil, fmt.Errorf("failed to load leave snapshot: %w", err)
	}

	// Считаем остатки по каждому рабочему году
	balances, err := snap.Balances(today, false)
	if err != nil {
		return nil, fmt.Errorf("failed to calculate balances: %w", err)
	}

	result := &Result{
		Balances: make([]YearBalance, 0, len(balances)),
	}

	for _, b := range balances {
		endDate := b.Year.To.AddDate(0, 0, -1)

		result.Balances = append(result.Balances, YearBalance{
			YearStart: b.Year.From.Format("02.01.2006"),
			YearEnd:   endDate.Format("02.01.2006"),
			Base:      b.Full[vacation.KindBase],
			Irregular: b.Full[vacation.KindIrregular],
			Seniority: b.Full[vacation.KindSeniority],
		})
	}

	return result, nil
}