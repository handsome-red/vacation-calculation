package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/handsome-red/vacation-calculation/internal/application/queries/balance/get_balance"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
)

type BalanceHandler struct {
	getBalanceUseCase		*get_balance.Handler
	templates               *Templates
	logger                  ports.Logger
}

func NewBalanceHandler(
	getBalanceUseCase		*get_balance.Handler,
	templates               *Templates,
	logger                  ports.Logger,
) *BalanceHandler {
	return &BalanceHandler{
		getBalanceUseCase: getBalanceUseCase,
		templates:         templates,
		logger:            logger,
	}
}

func (h *BalanceHandler) GetBalance(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	if userID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "userId is required"})
		return
	}

	result, err := h.getBalanceUseCase.Handle(r.Context(), get_balance.Query{UserID: userID})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	_ = json.NewEncoder(w).Encode(result)
}