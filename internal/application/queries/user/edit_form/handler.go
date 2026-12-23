package edit_form

import (
	"context"
	"fmt"
	"strconv"

	"github.com/handsome-red/vacation-calculation/internal/application/leavecalc"
	"github.com/handsome-red/vacation-calculation/internal/application/queries/user/register_form"
	"github.com/handsome-red/vacation-calculation/internal/domain/auth"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type Query struct {
	UserID string
	// Caller — кто изменяет: руководитель выбирает только свой теротдел.
	Caller auth.Caller
}

// Form — значения полей формы как строки: при ошибке показываются введённые значения.
type Form struct {
	LastName        string
	FirstName       string
	MiddleName      string
	Email           string
	BirthDate       string
	Position        string
	Experience      string
	HiredAt         string
	District        string
	Department      string
	WorkdayDuration string

	// Декрет (отпуск по уходу за ребёнком).
	WasInMaternity bool   // состояние в БД: при снятой галочке показывается блок выхода
	InMaternity    bool   // текущее значение чекбокса (из БД или введённое при ошибке)
	MaternityStart string // YYYY-MM-DD: сохранённая или введённая дата начала декрета
	ReturnDate     string // введённая дата выхода на работу (воспроизводится при ошибке)
	NewYearEnd     string // введённая новая дата окончания года (воспроизводится при ошибке)

	// Границы текущего рабочего года — данные для авторасчёта новой даты
	// окончания года при выходе из декрета.
	CurrentYearStart string
	CurrentYearEnd   string
}

type Result struct {
	UserID      string
	Positions   []register_form.PositionOption
	Districts   []register_form.DistrictOption
	Departments []register_form.DepartmentOption
	Today       string
	Form        Form
	Error       string
}

type Handler struct {
	userRepo ports.UserRepository
	options  *register_form.Handler
	leave    *leavecalc.Service
}

func NewHandler(userRepo ports.UserRepository, options *register_form.Handler, leave *leavecalc.Service) *Handler {
	return &Handler{userRepo: userRepo, options: options, leave: leave}
}

func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error) {
	id, err := user.ParseUserID(q.UserID)
	if err != nil {
		return nil, fmt.Errorf("%w: parse user id: %v", user.ErrUserNotFound, err)
	}
	u, err := h.userRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	options, err := h.options.Handle(ctx, register_form.Query{Districts: q.Caller.Scope()})
	if err != nil {
		return nil, err
	}

	form := Form{
		LastName:        u.LastName(),
		FirstName:       u.FirstName(),
		MiddleName:      u.MiddleName(),
		Email:           u.Email().Value(),
		BirthDate:       u.BirthDate().ISO(),
		Position:        u.Position().String(),
		Experience:      strconv.Itoa(u.ExperienceDays()),
		HiredAt:         u.HiredAt().Time().Format("2006-01-02"),
		District:        u.District().Code(),
		Department:      u.Department().Code,
		WorkdayDuration: strconv.Itoa(u.WorkdayDuration().Int()),
		WasInMaternity:  u.IsInMaternity(),
		InMaternity:     u.IsInMaternity(),
		MaternityStart:  u.MaternityStartISO(),
	}

	// Для сценария Б (выход из декрета): границы текущего — приостановленного —
	// рабочего года из расчёта, ограниченного датой начала декрета.
	if u.IsInMaternity() {
		if snap, _, err := h.leave.LoadAll(ctx, u); err == nil && len(snap.Stats) > 0 {
			last := snap.Stats[len(snap.Stats)-1]
			form.CurrentYearStart = vacation.DateOf(last.From).ISO()
			form.CurrentYearEnd = vacation.DateOf(last.To.AddDate(0, 0, -1)).ISO()
		}
	}

	return &Result{
		UserID:      u.ID().String(),
		Positions:   options.Positions,
		Districts:   options.Districts,
		Departments: options.Departments,
		Today:       options.Today,
		Form:        form,
	}, nil
}
