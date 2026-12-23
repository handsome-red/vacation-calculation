package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/commands/calendar/new_exception"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/get_calendar"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/get_user_calendar"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/new_calendar_day_form"
	"github.com/handsome-red/vacation-calculation/internal/domain/calendar"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/interfaces/http/dto"
)

type CalendarHandler struct {
	getCalendarUseCase        *get_calendar.Handler
	getUserCalendarUseCase    *get_user_calendar.Handler
	newCalendarDayUseCase     *new_calendar_day.Handler
	newCalendarDayFormUseCase *new_calendar_day_form.Handler
	templates                 *Templates
	logger                    ports.Logger
}

func NewCalendarHandler(
	getCalendarUseCase *get_calendar.Handler,
	userCalendarUseCase *get_user_calendar.Handler,
	newCalendarDayUseCase *new_calendar_day.Handler,
	newCalendarDayFormUseCase *new_calendar_day_form.Handler,
	templates *Templates,
	logger ports.Logger,
) *CalendarHandler {
	return &CalendarHandler{
		getCalendarUseCase:        getCalendarUseCase,
		getUserCalendarUseCase:    userCalendarUseCase,
		newCalendarDayUseCase:     newCalendarDayUseCase,
		newCalendarDayFormUseCase: newCalendarDayFormUseCase,
		templates:                 templates,
		logger:                    logger,
	}
}

func (h *CalendarHandler) GetUserCalendar(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	if userID == "" {
		http.Error(w, "userId is required", http.StatusBadRequest)
		return
	}

	year, ok := h.parseYear(w, r)
	if !ok {
		return
	}

	result, err := h.getUserCalendarUseCase.Handle(r.Context(), get_user_calendar.Query{
		UserID: userID,
		Year:   year,
	})
	if err != nil {
		h.logger.Error(r.Context(), "get user calendar failed",
			"user_id", userID, "year", year, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(dto.ToUserCalendarResponse(result)); err != nil {
		h.logger.Error(r.Context(), "encode calendar response", "error", err)
		return
	}
}

func (h *CalendarHandler) GetCalendar(w http.ResponseWriter, r *http.Request) {
	year, ok := h.parseYear(w, r)
	if !ok {
		return
	}

	result, err := h.getCalendarUseCase.Handle(r.Context(), get_calendar.Query{
		Year: year,
	})
	if err != nil {
		h.logger.Error(r.Context(), "get user calendar failed",
			"year", year, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(dto.ToCalendarResponse(result)); err != nil {
		h.logger.Error(r.Context(), "encode calendar response", "error", err)
		return
	}
}

// parseYear — параметр year запроса: некорректное значение (опечатка, год вне
// диапазона календаря) — ошибка клиента, а не сервиса: 400 и WARN в логах,
// чтобы посимвольный набор года в поле даты не засорял error-логи.
func (h *CalendarHandler) parseYear(w http.ResponseWriter, r *http.Request) (int, bool) {
	year := time.Now().Year()
	if s := r.URL.Query().Get("year"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil {
			h.logger.Warn(r.Context(), "invalid year parameter", "year", s)
			http.Error(w, "invalid year", http.StatusBadRequest)
			return 0, false
		}
		if !calendar.ValidYear(v) {
			h.logger.Warn(r.Context(), "invalid year parameter", "year", v)
			http.Error(w, "invalid year", http.StatusBadRequest)
			return 0, false
		}
		year = v
	}
	return year, true
}

func (h *CalendarHandler) GetCalendarPage(w http.ResponseWriter, r *http.Request) {
	year := time.Now().Year()
	if y := r.URL.Query().Get("year"); y != "" {
		if v, err := strconv.Atoi(y); err == nil {
			year = v
		}
	}

	data := map[string]any{
		"Title": "Календарь",
		"Year":  year,
	}
	if err := h.templates.Render(w, "calendar_page.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
