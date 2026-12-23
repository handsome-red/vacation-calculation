package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
)

type userRow struct {
	ID              string `db:"id"`
	Status          string `db:"status"`
	LastName        string `db:"last_name"`
	FirstName       string `db:"first_name"`
	MiddleName      string `db:"middle_name"`
	BirthDate       string `db:"birth_date"`
	Position        string `db:"position"`
	HiredAt         string `db:"hired_at"`
	Experience      int    `db:"experience"`
	DepartmentCode  string `db:"department_code"`
	DepartmentTitle string `db:"department_title"`
	DistrictCode    string `db:"district_code"`
	DistrictTitle   string `db:"district_title"`
	WorkdayDuration int    `db:"workday_duration"`
	Email           string `db:"email"`
	IsInvalid       int    `db:"is_invalid"`
	InMaternity     int    `db:"in_maternity"`
	// MaternityStartDate — дата начала декрета (YYYY-MM-DD); NULL — дата не указана.
	MaternityStartDate sql.NullString `db:"maternity_start_date"`
	Superadmin         int            `db:"superadmin"`
	Password           string         `db:"password"`
	CreatedAt          string         `db:"created_at"`
	UpdatedAt          string         `db:"updated_at"`
}

func (r *userRow) toDomain() (*user.User, error) {
	id, err := uuid.Parse(r.ID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}
	userID, err := user.NewUserID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	status, err := user.NewStatus(r.Status)
	if err != nil {
		return nil, fmt.Errorf("invalid status: %w", err)
	}

	email, err := user.NewEmail(r.Email)
	if err != nil {
		return nil, fmt.Errorf("invalid email: %w", err)
	}

	birthDate, err := user.NewBirthDate(r.BirthDate)
	if err != nil {
		return nil, fmt.Errorf("invalid birth_date: %w", err)
	}

	position, err := user.NewPosition(r.Position)
	if err != nil {
		return nil, fmt.Errorf("invalid position: %w", err)
	}

	hiredAt, err := user.NewHiredDate(r.HiredAt)
	if err != nil {
		return nil, fmt.Errorf("invalid hired_at: %w", err)
	}

	workdayDuration, err := user.NewWorkdayDuration(r.WorkdayDuration)
	if err != nil {
		return nil, fmt.Errorf("invalid workday_duration: %w", err)
	}

	var maternityStart *time.Time
	if r.MaternityStartDate.Valid && r.MaternityStartDate.String != "" {
		t, err := time.Parse(time.DateOnly, r.MaternityStartDate.String)
		if err != nil {
			return nil, fmt.Errorf("invalid maternity_start_date: %w", err)
		}
		t = t.UTC()
		maternityStart = &t
	}

	createdAt, err := parseSQLiteTime(r.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("invalid created_at: %w", err)
	}

	updatedAt, err := parseSQLiteTime(r.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("invalid updated_at: %w", err)
	}

	department := user.Department{
		Code:  r.DepartmentCode,
		Title: r.DepartmentTitle,
	}
	district := user.NewDistrict(r.DistrictCode, r.DistrictTitle)

	return user.ReconstructUser(user.UserParams{
		ID:              userID,
		Status:          status,
		Email:           email,
		Password:        user.NewPasswordFromHash(r.Password),
		FirstName:       r.FirstName,
		LastName:        r.LastName,
		MiddleName:      r.MiddleName,
		BirthDate:       birthDate,
		Position:        position,
		HiredAt:         hiredAt,
		ExperienceDays:  r.Experience,
		Department:      department,
		District:        district,
		WorkdayDuration: workdayDuration,
		IsInvalid:       r.IsInvalid != 0,
		InMaternity:     r.InMaternity != 0,
		MaternityStart:  maternityStart,
		Superadmin:      r.Superadmin == 1,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}), nil
}

func parseSQLiteTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("parse sqlite time %q", s)
}
