package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/handsome-red/vacation-calculation/internal/application/commands/balance/update_balance"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/balance/get_balance"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
)

type BalanceHandler struct {
	getBalanceUseCase		*get_balance.Handler
	updateBalanceUseCase	*update_balance.Handler
	templates               *Templates
	logger                  ports.Logger
}

func NewBalanceHandler(
	getBalanceUseCase		*get_balance.Handler,
	updateBalanceUseCase	*update_balance.Handler,
	templates               *Templates,
	logger                  ports.Logger,
) *BalanceHandler {
	return &BalanceHandler{
		getBalanceUseCase: getBalanceUseCase,
		updateBalanceUseCase: updateBalanceUseCase,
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

func (h *BalanceHandler) UpdateBalance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	userID := r.PathValue("userId")
	if userID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "userId is required"})
		return
	}

	var cmd update_balance.Command
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "некорректный формат запроса"})
		return
	}
	cmd.UserID = userID

	if err := h.updateBalanceUseCase.Handle(r.Context(), cmd); err != nil {
		if h.logger != nil {
			h.logger.Error(r.Context(), "update balance", "user_id", userID, "error", err)
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}