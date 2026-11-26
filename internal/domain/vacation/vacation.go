package vacation

import (
	"fmt"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

type Vacation struct {
	id VacationID

	userID user.UserID

	status VacationStatus // Approve /Reject

	kind Kind // Base / Irregular / Seniority
	// Дата отпуска
	vacationPeriod Period
	// Рабочий год откуда берутся отпуска
	workYearPeriod Period
	//
	transferredFrom *VacationID

	createdAt time.Time
	updatedAt time.Time
}

// Конструктор - создает валидный отпуск
// NewVacation создает новую заявку на отпуск (с проверкой инвариантов)
func NewVacation(
	id VacationID,
	userID user.UserID,
	kind Kind,
	vacationPeriod Period,
	workYearPeriod Period,
) (*Vacation, error) {
	if id.IsZero() {
		return nil, ErrEmptyVacationID
	}
	if userID.IsZero() {
		return nil, ErrEmptyUserID
	}
	if !kind.IsValid() {
		return nil, fmt.Errorf("%w: %v", ErrInvalidVacationKind, kind)
	}
	if vacationPeriod.IsZero() {
		return nil, ErrEmptyVacationPeriod
	}
	if workYearPeriod.IsZero() {
		return nil, ErrEmptyWorkYearPeriod
	}

	now := time.Now().UTC()

	return &Vacation{
		id:             id,
		userID:         userID,
		status:         StatusDraft,
		kind:           kind,
		vacationPeriod: vacationPeriod,
		workYearPeriod: workYearPeriod,
		createdAt:      now,
		updatedAt:      now,
	}, nil
}

func (v *Vacation) ChangePeriod(start, end date.Date, now time.Time) error {
	if v.Status() != StatusDraft {
		return ErrVacationNotEditable
	}
	period, err := NewPeriod(start, end)
	if err != nil {
		return err
	}
	v.vacationPeriod = period
	v.updatedAt = now.UTC()
	return nil
}

func (v *Vacation) Approve(now time.Time) error {
	if v.Status() != StatusDraft {
		return ErrVacationNotApprovable
	}
	v.status = StatusApproved
	v.updatedAt = now.UTC()
	return nil
}

func (v *Vacation) Reject(now time.Time) error {
	if v.Status() != StatusDraft {
		return ErrVacationNotRejectable
	}
	v.status = StatusCancelled
	v.updatedAt = now.UTC()
	return nil
}

// MarkTransferred помечает отпуск перенесённым: запись остаётся в истории,
// но больше не занимает даты и дни квоты.
func (v *Vacation) MarkTransferred(now time.Time) error {
	if !v.status.IsActive() {
		return ErrVacationNotTransferable
	}
	v.status = StatusTransferred
	v.updatedAt = now.UTC()
	return nil
}

// LinkTransferredFrom связывает запись с отпуском, который на неё перенесли.
func (v *Vacation) LinkTransferredFrom(id VacationID) error {
	if id.IsZero() || id == v.id {
		return ErrInvalidTransferID
	}
	if v.status != StatusDraft {
		return ErrVacationNotEditable
	}
	v.transferredFrom = &id
	return nil
}

func (v *Vacation) ChangeStatus(status VacationStatus, now time.Time) error {
	validatedStatus, err := NewVacationStatus(status.ISO())
	if err != nil {
		return err
	}
	// Перенос меняет статус только через MarkTransferred, и перенесённый отпуск
	// не возвращается в работу — иначе разойдётся история переносов.
	if v.status == validatedStatus || validatedStatus == StatusTransferred || v.status == StatusTransferred {
		return ErrStatusInvalid
	}
	v.status = validatedStatus
	v.updatedAt = now.UTC()
	return nil
}

func (v *Vacation) ID() VacationID                 { return v.id }
func (v *Vacation) VacationStatus() VacationStatus { return v.Status() }
func (v *Vacation) UserID() user.UserID            { return v.userID }
func (v *Vacation) StartDate() date.Date           { return v.vacationPeriod.start }
func (v *Vacation) EndDate() date.Date             { return v.vacationPeriod.end }
func (v *Vacation) Status() VacationStatus         { return v.status }
func (v *Vacation) CreatedAt() time.Time           { return v.createdAt }
func (v *Vacation) UpdatedAt() time.Time           { return v.updatedAt }

func (v *Vacation) Kind() Kind { return v.kind }

func (v *Vacation) WorkYearStart() date.Date { return v.workYearPeriod.start }
func (v *Vacation) WorkYearEnd() date.Date   { return v.workYearPeriod.end }

func (v *Vacation) TransferredFrom() *VacationID { return v.transferredFrom }

type ReconstructVacationParams struct {
	ID              VacationID
	UserID          user.UserID
	Status          VacationStatus
	Kind            Kind
	VacationPeriod  Period
	WorkYearPeriod  Period
	TransferredFrom *VacationID
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func ReconstructVacation(p ReconstructVacationParams) *Vacation {
	return &Vacation{
		id:              p.ID,
		userID:          p.UserID,
		status:          p.Status,
		kind:            p.Kind,
		vacationPeriod:  p.VacationPeriod,
		workYearPeriod:  p.WorkYearPeriod,
		transferredFrom: p.TransferredFrom,
		createdAt:       p.CreatedAt,
		updatedAt:       p.UpdatedAt,
	}
}
