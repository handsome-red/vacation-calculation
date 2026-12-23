package update_user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/handsome-red/vacation-calculation/internal/application/leavecalc"
	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/ports"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
)

type Handler struct {
	userRepo       ports.UserRepository
	districtRepo   ports.DistrictRepository
	departmentRepo ports.DepartmentRepository
	vacationRepo   ports.VacationRepository
	openingRepo    ports.OpeningUsageRepository
	workYearRepo   ports.WorkYearRepository
	leave          *leavecalc.Service
	hasher         ports.PasswordHasher
}

func NewHandler(
	userRepo ports.UserRepository,
	districtRepo ports.DistrictRepository,
	departmentRepo ports.DepartmentRepository,
	vacationRepo ports.VacationRepository,
	openingRepo ports.OpeningUsageRepository,
	workYearRepo ports.WorkYearRepository,
	leave *leavecalc.Service,
	hasher ports.PasswordHasher,
) *Handler {
	return &Handler{
		userRepo:       userRepo,
		districtRepo:   districtRepo,
		departmentRepo: departmentRepo,
		vacationRepo:   vacationRepo,
		openingRepo:    openingRepo,
		workYearRepo:   workYearRepo,
		hasher:         hasher,
		leave:          leave,
	}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

// Handle заменяет данные сотрудника. Дату приёма нельзя менять, пока есть действующие
// отпуска: они привязаны к началу рабочего года, и новые границы лет отвязали бы их
// от квот — уже списанные дни снова стали бы доступны.
func (h *Handler) Handle(ctx context.Context, cmd Command) error {
	id, err := user.ParseUserID(cmd.UserID)
	if err != nil {
		return fmt.Errorf("%w: parse user id: %v", user.ErrUserNotFound, err)
	}
	u, err := h.userRepo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if !cmd.Caller.Manages(u) {
		return ErrForbidden
	}

	email, err := user.NewEmail(cmd.Email)
	if err != nil {
		return invalid("некорректный e-mail")
	}
	other, err := h.userRepo.FindByEmail(ctx, email)
	if err != nil && !errors.Is(err, user.ErrUserNotFound) {
		return fmt.Errorf("check email: %w", err)
	}
	if err == nil && other.ID() != u.ID() {
		return invalid("этот e-mail уже используется другим сотрудником")
	}

	birthDate, err := user.NewBirthDate(cmd.BirthDate)
	if err != nil {
		return invalid("некорректная дата рождения")
	}
	position, err := user.NewPosition(cmd.Position)
	if err != nil {
		return invalid("выберите должность")
	}
	hiredAt, err := user.NewHiredDate(cmd.HiredAt)
	if err != nil {
		return invalid("некорректная дата приёма на работу")
	}
	workday, err := user.NewWorkdayDuration(cmd.WorkdayDuration)
	if err != nil {
		return invalid("продолжительность рабочего дня — от 1 до 8 часов")
	}
	district, err := h.districtRepo.FindByCode(ctx, cmd.DistrictCode)
	if err != nil {
		return invalid("выберите территориальный отдел")
	}
	if !cmd.Caller.ManagesDistrict(district.Code()) {
		return invalid("можно выбрать только территориальный отдел, которым вы руководите")
	}
	department, err := h.findDepartment(ctx, cmd.DepartmentCode, cmd.DistrictCode)
	if err != nil {
		return err
	}

	hiredChanged := !hiredAt.Time().Equal(u.HiredAt().Time())
	if hiredChanged {
		vacations, err := h.vacationRepo.FindByUserID(ctx, u.ID())
		if err != nil {
			return fmt.Errorf("find vacations: %w", err)
		}
		active := 0
		for _, v := range vacations {
			if v.Status().IsActive() {
				active++
			}
		}
		opening, err := h.openingRepo.ListByUser(ctx, u.ID())
		if err != nil {
			return fmt.Errorf("list opening usage: %w", err)
		}
		if len(opening) > 0 {
			return invalid("нельзя изменить дату приёма: к рабочим годам привязаны дни, использованные до начала учёта")
		}
		years, err := h.workYearRepo.ListByUser(ctx, u.ID())
		if err != nil {
			return fmt.Errorf("list work years: %w", err)
		}
		for _, y := range years {
			if y.Manual {
				return invalid("нельзя изменить дату приёма: границы рабочих лет заданы вручную. Сначала верните их расчёт")
			}
		}
		if active > 0 {
			return invalid("нельзя изменить дату приёма: у сотрудника %d действующих записей отпуска, привязанных к рабочим годам. Сначала отмените их", active)
		}
	}

	// Декрет (отпуск по уходу за ребёнком): состояние хранится в данных сотрудника,
	// история периодов не ведётся. Обрабатываем переходы состояния.
	wasInMaternity := u.IsInMaternity()
	maternityChanged := wasInMaternity != cmd.InMaternity
	if hiredChanged && maternityChanged {
		return invalid("нельзя одновременно менять дату приёма и состояние декрета: измените что-то одно")
	}

	// Целевая дата начала декрета для профиля.
	var newMaternityStart *time.Time
	switch {
	case wasInMaternity && cmd.InMaternity:
		// Сотрудник остаётся в декрете: сохранённая дата начала не меняется.
		if ms, ok := u.MaternityStartDate(); ok {
			t := ms
			newMaternityStart = &t
		}
	case !wasInMaternity && cmd.InMaternity:
		// Сценарий А: включение декрета.
		ms, err := h.validateMaternityStart(ctx, u, cmd.MaternityDate)
		if err != nil {
			return err
		}
		newMaternityStart = &ms
	}

	// Сценарий Б: выход из декрета. Новый конец приостановленного рабочего года
	// берём из расчёта «до» — пока состояние декрета ещё активно в памяти.
	var exitYear vacation.WorkYear
	if wasInMaternity && !cmd.InMaternity {
		y, err := h.maternityExitYear(ctx, u, cmd)
		if err != nil {
			return err
		}
		exitYear = y
	}

	var newPassword *user.Password
	if cmd.Password != "" {
		if n := utf8.RuneCountInString(cmd.Password); n < 8 || len(cmd.Password) > 72 {
			return invalid("пароль — от 8 символов (не больше 72 байт)")
		}
		hash, err := h.hasher.HashPassword(ctx, cmd.Password)
		if err != nil {
			return fmt.Errorf("hash password: %w", err)
		}
		p := user.NewPasswordFromHash(hash)
		newPassword = &p
	}

	err = u.UpdateProfile(user.Profile{
		LastName:        cmd.LastName,
		FirstName:       cmd.FirstName,
		MiddleName:      cmd.MiddleName,
		BirthDate:       birthDate,
		Position:        position,
		HiredAt:         hiredAt,
		ExperienceDays:  cmd.Experience,
		Department:      department,
		District:        district,
		WorkdayDuration: workday,
		Email:           email,
		InMaternity:     cmd.InMaternity,
		MaternityStart:  newMaternityStart,
	})
	switch {
	case errors.Is(err, user.ErrNameRequired):
		return invalid("укажите фамилию, имя и отчество")
	case errors.Is(err, user.ErrExperienceInvalid):
		return invalid("стаж — целое неотрицательное число дней")
	case errors.Is(err, user.ErrMaternityDateRequired):
		return invalid("укажите дату начала декрета")
	case err != nil:
		return err
	}

	if newPassword != nil {
		if err := u.ChangePassword(*newPassword); err != nil {
			return fmt.Errorf("change password: %w", err)
		}
	}

	// Сохранённые годы считаны от прежней даты приёма: они сохранятся заново от новой.
	// Удаляются до сохранения сотрудника — при ошибке сохранения годы просто посчитаются
	// от прежней даты.
	if hiredChanged {
		if err := h.workYearRepo.DeleteByUser(ctx, u.ID()); err != nil {
			return fmt.Errorf("delete work years: %w", err)
		}
	}

	if maternityChanged {
		if cmd.InMaternity {
			// Сценарий А: включение декрета. Границы рабочих лет ограничиваются
			// датой начала декрета «на лету», сохранённые годы не меняются.
			// Общий стаж выслуги продолжает считаться до текущей даты.
			if err := h.userRepo.Save(ctx, u); err != nil {
				return fmt.Errorf("save user: %w", err)
			}
			return nil
		}

		// Сценарий Б: выход из декрета. Новый конец приостановленного рабочего года
		// фиксируется в work_years (manual = 1), флаг декрета сбрасывается и дата
		// начала очищается; отпуска и использованные дни перебиндиваются, расчёт
		// рабочих лет возобновляется от новой сдвинутой даты.
		err := h.leave.WithRebind(ctx, u.ID(), nil, func() error {
			if err := h.workYearRepo.UpsertManual(ctx, u.ID(), exitYear); err != nil {
				return fmt.Errorf("save work year end: %w", err)
			}
			return h.userRepo.Save(ctx, u)
		})
		if errors.Is(err, leavecalc.ErrRebind) {
			return invalid("%s", err.Error())
		}
		if err != nil {
			return fmt.Errorf("close maternity: %w", err)
		}
		return nil
	}

	if err := h.userRepo.Save(ctx, u); err != nil {
		return fmt.Errorf("save user: %w", err)
	}
	return nil
}

// validateMaternityStart — дата начала декрета при включении: корректная, не раньше
// даты приёма, не позже сегодня и внутри текущего рабочего года. Отпуска, начинающиеся
// после текущего рабочего года, блокируются: их год при декрете не сгенерируется.
func (h *Handler) validateMaternityStart(ctx context.Context, u *user.User, raw string) (time.Time, error) {
	ms, err := date.ParseDate(strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, invalid("укажите корректную дату начала декрета")
	}
	if ms.Time().Before(u.HiredAt().Time()) {
		return time.Time{}, invalid("дата начала декрета не может быть раньше даты приёма на работу")
	}
	today := vacation.DateOf(time.Now().UTC())
	if ms.After(today) {
		return time.Time{}, invalid("дата начала декрета не может быть в будущем")
	}
	snap, _, err := h.leave.LoadAll(ctx, u)
	if err != nil {
		return time.Time{}, fmt.Errorf("load: %w", err)
	}
	if len(snap.Stats) == 0 {
		return time.Time{}, fmt.Errorf("load: нет рабочих лет")
	}
	// Текущий рабочий год — тот, в который попадает сегодня (последний год
	// расчёта может уходить в горизонт планирования на годы вперёд).
	var current *vacation.YearStat
	for i := range snap.Stats {
		if !today.Time().Before(snap.Stats[i].From) && today.Time().Before(snap.Stats[i].To) {
			current = &snap.Stats[i]
			break
		}
	}
	if current != nil && ms.Time().Before(current.From) {
		return time.Time{}, invalid("дата начала декрета должна попадать в текущий рабочий год (%s – %s)",
			current.From.Format("02.01.2006"), current.To.AddDate(0, 0, -1).Format("02.01.2006"))
	}
	vacations, err := h.vacationRepo.FindByUserID(ctx, u.ID())
	if err != nil {
		return time.Time{}, fmt.Errorf("find vacations: %w", err)
	}
	for _, v := range vacations {
		if current == nil {
			break
		}
		// Отпуск, начинающийся после текущего рабочего года, при декрете потеряет
		// привязку: его год не сгенерируется, пока идёт отпуск по уходу.
		if v != nil && v.Status().IsActive() && v.StartDate().Time().After(current.To) {
			return time.Time{}, invalid("нельзя включить декрет: есть действующий отпуск с %s, привязанный к будущим рабочим годам. Сначала отмените его",
				v.StartDate().Time().Format("02.01.2006"))
		}
	}
	return ms.Time(), nil
}

// maternityExitYear — приостановленный декретом рабочий год с новым концом, заданным
// администратором. Дата окончания обязательна и не может быть раньше начала года;
// номер года — позиция в расчёте «до» (годы идут подряд с первого). Дата выхода
// на работу необязательна: в форме она нужна только для авторасчёта.
func (h *Handler) maternityExitYear(ctx context.Context, u *user.User, cmd Command) (vacation.WorkYear, error) {
	if strings.TrimSpace(cmd.NewYearEnd) == "" {
		return vacation.WorkYear{}, invalid("укажите новую дату окончания текущего рабочего года")
	}
	newEnd, err := date.ParseDate(cmd.NewYearEnd)
	if err != nil {
		return vacation.WorkYear{}, invalid("укажите корректную новую дату окончания текущего рабочего года")
	}
	if cmd.ReturnDate != "" {
		if _, err := date.ParseDate(cmd.ReturnDate); err != nil {
			return vacation.WorkYear{}, invalid("некорректная дата выхода на работу")
		}
	}
	snap, _, err := h.leave.LoadAll(ctx, u) // u ещё в декрете: годы ограничены датой декрета
	if err != nil {
		return vacation.WorkYear{}, fmt.Errorf("load: %w", err)
	}
	if len(snap.Stats) == 0 {
		return vacation.WorkYear{}, invalid("у сотрудника нет активного рабочего года")
	}
	last := snap.Stats[len(snap.Stats)-1]
	if newEnd.Before(vacation.DateOf(last.From)) {
		return vacation.WorkYear{}, invalid("новая дата окончания текущего рабочего года не может быть раньше его начала (%s)",
			last.From.Format("02.01.2006"))
	}
	return vacation.WorkYear{
		Number: len(snap.Stats),
		Start:  vacation.DateOf(last.From),
		End:    newEnd, // последний день года, включительно
		Manual: true,
	}, nil
}

// findDepartment — район/отдел из справочника: республиканский либо этого теротдела.
func (h *Handler) findDepartment(ctx context.Context, code, districtCode string) (user.Department, error) {
	departments, err := h.departmentRepo.ListWithDistrict(ctx)
	if err != nil {
		return user.Department{}, fmt.Errorf("list departments: %w", err)
	}
	for _, d := range departments {
		if d.Department.Code != code {
			continue
		}
		if d.DistrictCode != "" && d.DistrictCode != districtCode {
			return user.Department{}, invalid("район/отдел не относится к выбранному территориальному отделу")
		}
		return d.Department, nil
	}
	return user.Department{}, invalid("выберите район/отдел")
}
