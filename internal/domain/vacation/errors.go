package vacation

import (
	"errors"
	"fmt"
)

var (
	ErrIDEmpty = errors.New("id is empty")

	ErrVacationIDEmpty    = errors.New("vacation id is empty")
	ErrUserIDEmpty        = errors.New("user id is empty")
	ErrStartDateEmpty     = errors.New("start date is empty")
	ErrEndDateEmpty       = errors.New("end date is empty")
	ErrEndDateBeforeStart = errors.New("end date is before start date")
	ErrWorkYearStartEmpty = errors.New("work year start is empty")
	ErrStatusInvalid      = errors.New("status is invalid")

	ErrCalendarDayDateEmpty   = errors.New("calendar day date is empty")
	ErrCalendarDayNameEmpty   = errors.New("calendar day name is empty")
	ErrCalendarDayTypeInvalid = errors.New("calendar day type is invalid")
	ErrCalendarDayNotFound    = errors.New("calendar day not found")

	ErrStatusNotFound   = errors.New("status not found")
	ErrVacationNotFound = errors.New("отпуск не найден")

	ErrVacationNotRejectable   = errors.New("vacation is not rejectable")
	ErrVacationNotEditable     = errors.New("vacation is not editable")
	ErrVacationNotApprovable   = errors.New("vacation is not approvable")
	ErrVacationNotTransferable = fmt.Errorf("%w: перенести можно только черновик или утверждённый отпуск", ErrInvalidInput)
	ErrTransferReasonEmpty     = fmt.Errorf("%w: укажите причину переноса", ErrInvalidInput)

	ErrInvalidEmployeeID = errors.New("invalid employee id")
	ErrInvalidDateRange  = errors.New("start date must be before end date")
	ErrZeroDays          = errors.New("vacation must be at least 1 day")
	ErrAlreadyProcessed  = errors.New("vacation already processed")

	ErrCalcInvalidTime = errors.New("hired after now")
	ErrCalcEmptyStats  = errors.New("empty status")
	// ErrWorkYearsInvalid — сохранённые рабочие годы не согласуются с датой приёма.
	ErrWorkYearsInvalid = errors.New("сохранённые рабочие годы некорректны")

	ErrEmptyDate = errors.New("start and end dates cannot be zero")
	ErrInvalidPeriod = errors.New("start date cannot be after end date")


	ErrNegativeBalance     = errors.New("balance days cannot be negative")
	ErrInsufficientBalance = errors.New("insufficient vacation balance")
	ErrInvalidVacationKind = errors.New("invalid vacation kind")
	ErrInvalidDaysCount    = errors.New("days count must be positive")

	ErrEmptyVacationID     = errors.New("vacation id cannot be empty")
	ErrEmptyUserID         = errors.New("user id cannot be empty")
	ErrEmptyVacationPeriod = errors.New("vacation period cannot be zero")
	ErrEmptyWorkYearPeriod = errors.New("work year period cannot be zero")

	ErrInvalidTransferID = errors.New("invalid transferred vacation id")

	ErrForbidden = errors.New("действие запрещено")
)
