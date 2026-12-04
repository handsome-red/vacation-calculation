package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/commands/vacation/approve_vacation"
	"github.com/handsome-red/vacation-calculation/internal/application/commands/vacation/change_status"
	"github.com/handsome-red/vacation-calculation/internal/application/commands/vacation/create_vacations"
	"github.com/handsome-red/vacation-calculation/internal/application/commands/vacation/delete_vacation"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/bids_page"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/export_report"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/get_user_vacations"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/vacation/get_vacation_form"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/handsome-red/vacation-calculation/internal/interfaces/http/middleware"
	authmiddleware "github.com/handsome-red/vacation-calculation/internal/interfaces/http/middleware"
)

type quotaDTO struct {
	Total   int `json:"total"`
	Blocked int `json:"blocked"`
}
type yearStatDTO struct {
	Year      string   `json:"year"`
	Start     string   `json:"start"`
	Base      quotaDTO `json:"base"`
	Seniority quotaDTO `json:"seniority"`
	Irregular quotaDTO `json:"irregular"`
}
type appData struct {
	UserID        string        `json:"userId"`
	HasActiveYear bool          `json:"hasActiveYear"`
	Available     int           `json:"available"`
	YearStats     []yearStatDTO `json:"yearStats"`
}

type userVacationsResponse struct {
	CanManage bool                            `json:"can_manage"`
	UserID    string                          `json:"user_id"`
	Vacations []get_user_vacations.Vacations  `json:"vacations"`
	Hidden    int                             `json:"hidden"`
	Opening   []get_user_vacations.OpeningRow `json:"opening"`
	ShowAll   bool                            `json:"show_all"`
	Statuses  []vacationStatusOption          `json:"statuses"`
}

type vacationStatusOption struct {
	Code  string
	Label string
}

type VacationHandler struct {
	bidsPageUseCase         *bids_page.Handler
	createVacationUseCase   *create_vacations.Handler
	approveVacationUseCase  *approve_vacation.Handler
	changeStatusUseCase     *change_status.Handler
	deleteVacationUseCase   *delete_vacation.Handler
	getUserVacationsUseCase *get_user_vacations.Handler
	getVacationFormUseCase  *get_vacation_form.Handler
	exportReportUseCase     *export_report.Handler
	templates               *Templates
	logger                  ports.Logger
}

func NewVacationHandler(
	bidsPageUseCase *bids_page.Handler,
	createVacationUseCase *create_vacations.Handler,
	approveVacationUseCase *approve_vacation.Handler,
	changeStatusUseCase *change_status.Handler,
	deleteVacationUseCase *delete_vacation.Handler,
	getUserVacationsUseCase *get_user_vacations.Handler,
	getVacationFormUseCase *get_vacation_form.Handler,
	exportReportUseCase *export_report.Handler,
	templates *Templates,
	logger ports.Logger,
) *VacationHandler {
	return &VacationHandler{
		bidsPageUseCase:         bidsPageUseCase,
		createVacationUseCase:   createVacationUseCase,
		approveVacationUseCase:  approveVacationUseCase,
		changeStatusUseCase:     changeStatusUseCase,
		deleteVacationUseCase:   deleteVacationUseCase,
		getUserVacationsUseCase: getUserVacationsUseCase,
		getVacationFormUseCase:  getVacationFormUseCase,
		exportReportUseCase:     exportReportUseCase,
		templates:               templates,
		logger:                  logger,
	}
}

func (h *VacationHandler) loadUserVacations(r *http.Request) (*userVacationsResponse, int, error) {
	id := r.PathValue("userId")
	userID, err := user.ParseUserID(id)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	showAll := r.URL.Query().Get("all") == "1"
	result, err := h.getUserVacationsUseCase.Handle(r.Context(), get_user_vacations.Query{
		UserID: userID.String(),
		All:    showAll,
	})
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	return &userVacationsResponse{
		CanManage: managesTarget(r, userID.String()),
		UserID:    userID.String(),
		Vacations: result.Vacations,
		Hidden:    result.Hidden,
		Opening:   result.Opening,
		ShowAll:   showAll,
		Statuses: []vacationStatusOption{
			{vacation.StatusDraft.ISO(), vacation.StatusDraft.String()},
			{vacation.StatusApproved.ISO(), vacation.StatusApproved.String()},
			{vacation.StatusCancelled.ISO(), vacation.StatusCancelled.String()},
		},
	}, http.StatusOK, nil
}

func (h *VacationHandler) GetVacations(w http.ResponseWriter, r *http.Request) {
	data, status, err := h.loadUserVacations(r)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(data)
}

func (h *VacationHandler) GetVacationsPage(w http.ResponseWriter, r *http.Request) {
	data, status, err := h.loadUserVacations(r)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	if err := h.templates.Render(w, "vacations.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *VacationHandler) CreateVacation(w http.ResponseWriter, r *http.Request) {
	caller, ok := middleware.CallerFromContext(r.Context())
	if !ok {
		http.Error(w, "Необходим вход", http.StatusUnauthorized)
		return
	}

	var cmd create_vacations.Command
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	result, err := h.createVacationUseCase.Handle(r.Context(), cmd, caller)
	if err != nil {
		http.Error(w, err.Error(), vacationErrorStatus(err))
		return
	}

	if len(result.Warnings) > 0 {
		h.logger.Warn(r.Context(), "vacation created by admin bypassing rules",
			"user_id", cmd.UserID, "admin_id", caller.UserID.String(), "warnings", result.Warnings)
	}
	h.logger.Info(r.Context(), "vacation created successfully")
	middleware.AuditDetail(r.Context(), describePeriods(cmd.Periods, result.Warnings))
	http.Redirect(w, r, "/vacations/users/"+cmd.UserID, http.StatusSeeOther)
}

// describePeriods — периоды нового отпуска для журнала изменений и обойдённые правила.
func describePeriods(periods []create_vacations.Period, warnings []string) string {
	parts := make([]string, len(periods))
	for i, p := range periods {
		s := p.Start.Time().Format("02.01.2006") + "–" + p.End.Time().Format("02.01.2006")
		if p.Kind != vacation.KindAuto {
			s = p.Kind.Label() + " " + s
		}
		parts[i] = s
	}
	s := strings.Join(parts, "; ")
	if len(warnings) > 0 {
		s += ". В обход правил: " + strings.Join(warnings, "; ")
	}
	return s
}

type allocationDTO struct {
	Start         string `json:"start"`
	End           string `json:"end"`
	Kind          string `json:"kind"`
	KindLabel     string `json:"kindLabel"`
	WorkYearStart string `json:"workYearStart"`
	Days          int    `json:"days"`
}

// PreviewVacation возвращает распределение выбранных периодов по квотам рабочих лет,
// ничего не сохраняя. Ошибки правил отдаются как {"error": "..."} с кодом 400.
func (h *VacationHandler) PreviewVacation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	caller, ok := middleware.CallerFromContext(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Необходим вход"})
		return
	}

	var cmd create_vacations.Command
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	result, err := h.createVacationUseCase.Preview(r.Context(), cmd, caller)
	if err != nil {
		w.WriteHeader(vacationErrorStatus(err))
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	out := make([]allocationDTO, 0, len(result.Allocations))
	for _, a := range result.Allocations {
		out = append(out, allocationDTO{
			Start:         a.Start.ISO(),
			End:           a.End.ISO(),
			Kind:          string(a.Kind),
			KindLabel:     a.Kind.Label(),
			WorkYearStart: a.WorkYearStart.ISO(),
			Days:          a.Days,
		})
	}
	years := make([]yearStatDTO, 0, len(result.Years))
	for _, y := range result.Years {
		years = append(years, yearStatDTO{
			Year:      get_vacation_form.FormatYearRange(y.Year),
			Start:     vacation.DateOf(y.Year.From).ISO(),
			Base:      quotaDTO{Total: y.Year.Base, Blocked: y.Used.Base},
			Seniority: quotaDTO{Total: y.Year.Seniority, Blocked: y.Used.Seniority},
			Irregular: quotaDTO{Total: y.Year.Irregular, Blocked: y.Used.Irregular},
		})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"allocations": out, "warnings": result.Warnings, "notices": result.Notices, "years": years})
}

// limitRequest — уже выбранные периоды заявки и начало нового периода вида kind.
type limitRequest struct {
	create_vacations.Command
	Kind  string `json:"kind"`
	Start string `json:"start"`
}

// VacationLimit возвращает, до какого дня можно продлить новый период: сколько дней
// выбранного вида осталось с учётом уже выбранных периодов. Ошибки — {"error": "..."}.
func (h *VacationHandler) VacationLimit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	fail := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
	}

	caller, ok := middleware.CallerFromContext(r.Context())
	if !ok {
		fail(http.StatusUnauthorized, "Необходим вход")
		return
	}

	var req limitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}
	kind := vacation.KindAuto
	if req.Kind != "" && req.Kind != "auto" {
		k, err := vacation.NewKind(req.Kind)
		if err != nil {
			fail(http.StatusBadRequest, "неизвестный вид отпуска")
			return
		}
		kind = k
	}
	start, err := date.ParseDate(req.Start)
	if err != nil {
		fail(http.StatusBadRequest, "некорректная дата начала")
		return
	}

	limit, err := h.createVacationUseCase.Limit(r.Context(), req.Command, kind, start, caller)
	if err != nil {
		fail(vacationErrorStatus(err), err.Error())
		return
	}
	out := map[string]any{"days": limit.Days, "unlimited": limit.Unlimited, "lastDay": nil}
	if limit.Days > 0 {
		out["lastDay"] = limit.LastDay.ISO()
	}
	_ = json.NewEncoder(w).Encode(out)
}

// managesTarget — смотрящий управляет сотрудником targetID (права администратора).
// Маршруты под RequireSelfOrManager пускают к чужим данным только тех, кто ими
// управляет; к своим — всех, тогда права зависят от теротделов самого смотрящего.
func managesTarget(r *http.Request, targetID string) bool {
	u, ok := authmiddleware.UserFromContext(r.Context())
	if !ok || u == nil {
		return false
	}
	if !strings.EqualFold(u.ID().String(), targetID) {
		return true
	}
	return u.Manages(u)
}

func vacationErrorStatus(err error) int {
	switch {
	case errors.Is(err, vacation.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, vacation.ErrInvalidInput), errors.Is(err, vacation.ErrBasicVacationRules):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func (h *VacationHandler) GetVacationForm(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	if userID == "" {
		http.Error(w, "userId is required", http.StatusBadRequest)
		return
	}

	result, err := h.getVacationFormUseCase.Handle(r.Context(), get_vacation_form.Query{
		UserID: userID,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	yearStats := make([]yearStatDTO, len(result.YearStats))
	for i, y := range result.YearStats {
		yearStats[i] = yearStatDTO{
			Year:      y.Year,
			Start:     y.Start,
			Base:      quotaDTO{Total: y.Base.Total, Blocked: y.Base.Blocked},
			Seniority: quotaDTO{Total: y.Seniority.Total, Blocked: y.Seniority.Blocked},
			Irregular: quotaDTO{Total: y.Irregular.Total, Blocked: y.Irregular.Blocked},
		}
	}

	raw, err := json.Marshal(appData{
		UserID:        result.UserID,
		HasActiveYear: result.HasActiveYear,
		Available:     result.Available,
		YearStats:     yearStats,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	now := time.Now()
	year := now.Year()
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y >= 2000 && y <= 2100 {
		year = y
	}
	data := map[string]any{
		"Year":      year,
		"CanManage": managesTarget(r, result.UserID),
		"Cmd":       create_vacations.Command{UserID: result.UserID},
		"Error":     "",
		"Calendar": CalendarProps{
			UserID:    result.UserID,
			Year:      now.Year(),
			Month:     int(now.Month()),
			FromField: "start_date",
			ToField:   "end_date",
		},
		"Balance": struct {
			HasActiveYear bool
			Available     int
		}{result.HasActiveYear, result.Available},
		"AppDataJSON": template.JS(raw),
		"Warnings":    result.Warnings,
	}

	if err := h.templates.Render(w, "vacation_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *VacationHandler) ApproveVacation(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	vacationID := r.PathValue("id")

	cmd := approve_vacation.Command{
		UserID:     userID,
		VacationID: vacationID,
	}

	_, err := h.approveVacationUseCase.Handle(r.Context(), cmd)
	if err != nil {
		h.logger.Error(r.Context(), "failed to approve vacation", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	h.logger.Info(r.Context(), "vacation approved successfully")
	w.WriteHeader(http.StatusNoContent)
}

func (h *VacationHandler) ChangeVacationStatus(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	cmd := change_status.Command{
		UserID:     r.PathValue("userId"),
		VacationID: r.PathValue("id"),
		Status:     r.FormValue("status"),
	}
	if err := h.changeStatusUseCase.Handle(r.Context(), cmd); err != nil {
		h.logger.Error(r.Context(), "failed to change vacation status", "error", err)
		if errors.Is(err, vacation.ErrStatusInvalid) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *VacationHandler) ExportReport(w http.ResponseWriter, r *http.Request) {
	year := r.URL.Query().Get("year")

	if year == "" {
		http.Error(w, "не указан год", http.StatusBadRequest)
		return
	}

	data, err := h.exportReportUseCase.Handle(r.Context(), export_report.Query{
		Year:         0,
		DistrictCode: "",
	})
	if err != nil {
		h.logger.Info(r.Context(), "export vacation repor", "error", err)
		http.Error(w, "не удалось сформировать отчёт", http.StatusInternalServerError)
		return
	}

	// TODO
	_ = data
}

// DeleteVacation удаляет запись отпуска из базы (ошибочно внесённую). В журнал
// изменений попадают вид, даты и статус удалённой записи.
func (h *VacationHandler) DeleteVacation(w http.ResponseWriter, r *http.Request) {
	cmd := delete_vacation.Command{UserID: r.PathValue("userId"), VacationID: r.PathValue("id")}
	v, err := h.deleteVacationUseCase.Handle(r.Context(), cmd)
	if err != nil {
		h.logger.Error(r.Context(), "failed to delete vacation", "error", err)
		status := http.StatusInternalServerError
		if errors.Is(err, vacation.ErrVacationNotFound) {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}
	middleware.AuditDetail(r.Context(), fmt.Sprintf("%s, %s–%s, статус: %s", v.Kind().Label(),
		v.StartDate().Time().Format("02.01.2006"), v.EndDate().Time().Format("02.01.2006"), v.Status().String()))
	http.Redirect(w, r, "/vacations/api/v1/users/"+cmd.UserID+"/vacations", http.StatusSeeOther)
}

// func parseBidsQuery(r *http.Request) bids_page.Query {
// 	now := time.Now()
// 	nowStr := r.URL.Query().Get("now")
// 	if nowStr == "" {
// 		nowStr = now.Format("2006-01-02")
// 	}

// 	fromStr := r.URL.Query().Get("from")
// 	if fromStr == "" {
// 		fromStr = now.AddDate(0, 0, 28).Format("2006-01-02")
// 	}

// 	return bids_page.Query{
// 		From: fromStr,
// 		Now:  nowStr,
// 	}
// }

func (h *VacationHandler) GetBids(w http.ResponseWriter, r *http.Request) {
	result, err := h.bidsPageUseCase.Handle(r.Context(), bids_page.Query{
		Now: r.URL.Query().Get("now"),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(result)
}

func (h *VacationHandler) GetBidsPage(w http.ResponseWriter, r *http.Request) {
	data, err := h.bidsPageUseCase.Handle(r.Context(), bids_page.Query{
		Now: r.URL.Query().Get("now"),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := h.templates.Render(w, "bids.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
