// internal/interfaces/http/handlers/balance_handler.go — страница редактирования остатков
// дней отпуска рабочего года сотрудника (администратор и руководители).
package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/handsome-red/vacation-calculation/internal/application/commands/user/update_vacation_balance"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	authmiddleware "github.com/handsome-red/vacation-calculation/internal/interfaces/http/middleware"
)

type BalanceHandler struct {
	getForEdit *update_vacation_balance.Handler
	update     *update_vacation_balance.Handler
	templates  *Templates
	logger     ports.Logger
}

func NewBalanceHandler(
	getForEdit *update_vacation_balance.Handler,
	update *update_vacation_balance.Handler,
	templates *Templates,
	logger ports.Logger,
) *BalanceHandler {
	return &BalanceHandler{
		getForEdit: getForEdit,
		update:     update,
		templates:  templates,
		logger:     logger,
	}
}

// Page — HTML-страница редактирования остатков дней отпуска за рабочий год.
func (h *BalanceHandler) Page(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	yearStart := chi.URLParam(r, "yearStart")

	dto, err := h.getForEdit.GetForEdit(r.Context(), userID, yearStart)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	if err := h.templates.Render(w, "balances.html", dto); err != nil {
		h.logger.Error(r.Context(), "render balances page failed", "error", err)
	}
}

// Update — POST-обработчик сохранения изменённых остатков.
func (h *BalanceHandler) Update(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	id := chi.URLParam(r, "id")
	yearStart := chi.URLParam(r, "yearStart")

	cmd := update_vacation_balance.Command{
		UserID:          id,
		WorkYearStart:   yearStart,
		BaseDays:        parseInt(r.FormValue("base_days")),
		SeniorityDays:   parseInt(r.FormValue("seniority_days")),
		IrregularDays:   parseInt(r.FormValue("irregular_days")),
		CarryoverDays:   parseInt(r.FormValue("carryover_days")),
	}

	err := h.update.Handle(r.Context(), cmd)
	if err == nil {
		caller, _ := authmiddleware.CallerFromContext(r.Context())
		var callerName string
		if caller.ID != "" {
			callerName = caller.Initials()
		}
		h.logger.Info(r.Context(), "vacation balance updated",
			"user_id", id,
			"work_year_start", yearStart,
			"admin_caller", callerName,
		)
		http.Redirect(w, r, "/vacations/users/"+id+"/balances/"+yearStart, http.StatusSeeOther)
		return
	}
	if !errors.Is(err, update_vacation_balance.ErrInvalidInput) {
		h.renderError(w, r, err)
		return
	}

	dto, verr := h.getForEdit.GetForEdit(r.Context(), id, yearStart)
	if verr != nil {
		h.renderError(w, r, verr)
		return
	}
	dto.Error = err.Error()
	w.WriteHeader(http.StatusBadRequest)
	if err := h.templates.Render(w, "balances.html", dto); err != nil {
		h.logger.Error(r.Context(), "render balances page with error failed", "error", err)
	}
}

func (h *BalanceHandler) renderError(w http.ResponseWriter, r *http.Request, err error) {
	if IsUserNotFound(err) {
		h.logger.Error(r.Context(), "get balance page failed", "error", err)
		http.Error(w, RenderErrorText(err), http.StatusNotFound)
		return
	}
	RenderUserError(w, r, h.logger, "balances", err)
}

func parseInt(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}