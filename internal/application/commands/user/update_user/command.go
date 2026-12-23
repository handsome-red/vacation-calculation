package update_user

import (
	"errors"

	"github.com/handsome-red/vacation-calculation/internal/domain/auth"
)

// ErrInvalidInput — данные формы некорректны; текст ошибки показывается администратору.
var ErrInvalidInput = errors.New("неверные данные")

// ErrForbidden — вызывающий не управляет этим сотрудником.
var ErrForbidden = errors.New("доступ запрещён")

type Command struct {
	UserID          string
	LastName        string
	FirstName       string
	MiddleName      string
	BirthDate       string
	Position        string
	HiredAt         string
	Experience      int
	DepartmentCode  string
	DistrictCode    string
	WorkdayDuration int
	Email           string
	InMaternity     bool
	// MaternityDate — дата начала декрета (YYYY-MM-DD); обязательна при включении
	// декрета (сценарий А). По умолчанию в форме подставляется текущая дата.
	MaternityDate string
	// ReturnDate — дата выхода на работу (YYYY-MM-DD); необязательное поле для
	// авторасчёта новой даты окончания рабочего года.
	ReturnDate string
	// NewYearEnd — новая дата окончания текущего рабочего года (YYYY-MM-DD);
	// обязательна при выключении декрета (сценарий Б).
	NewYearEnd string
	// Password — новый пароль; пусто — не менять.
	Password string
	// Caller — кто изменяет: администратор или руководитель теротдела сотрудника.
	Caller auth.Caller
}
