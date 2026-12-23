package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/commands/schedule/approve_schedule"
	"github.com/handsome-red/vacation-calculation/internal/application/commands/user/register_user"
	"github.com/handsome-red/vacation-calculation/internal/application/commands/user/update_user"
	"github.com/handsome-red/vacation-calculation/internal/application/leavecalc"
	"github.com/handsome-red/vacation-calculation/internal/domain/auth"
	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/hasher"
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/persistence/sqlite"
	"github.com/jmoiron/sqlx"
)

func openTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlite.NewDB(context.Background(), sqlite.Config{Path: filepath.Join(t.TempDir(), "test.db")}, testLogger{})
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func registerEmployee(t *testing.T, db *sqlx.DB, email, department string) user.UserID {
	t.Helper()
	register := register_user.NewHandler(sqlite.NewUserRepository(db), sqlite.NewDistrictRepository(db), hasher.NewBcryptHasher(4), testLogger{})
	created, err := register.Handle(context.Background(), register_user.Command{
		Email: email, Password: "test-password-123", FirstName: "Иван", LastName: "Иванов",
		MiddleName: "Иванович", BirthDate: "1990-01-01", HiredAt: "2020-01-01",
		Position: "software_engineer", DistrictCode: "kazan", DepartmentCode: department,
		WorkdayDuration: 8,
	})
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	id, err := user.ParseUserID(created.UserID)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// admin — права администратора для вызовов use case без HTTP.
var admin = auth.Caller{IsAdmin: true}

// newUpdateHandler — use case обновления сотрудника со всеми репозиториями тестовой БД.
func newUpdateHandler(db *sqlx.DB) *update_user.Handler {
	repo := sqlite.NewUserRepository(db)
	vacations := sqlite.NewVacationRepository(db)
	opening := sqlite.NewOpeningUsageRepository(db)
	workYears := sqlite.NewWorkYearRepository(db)
	leave := leavecalc.NewService(repo, vacations, sqlite.NewShiftRepository(db),
		sqlite.NewCalendarDayRepository(db), opening, workYears, vacation.NewWorkYearCalculator())
	return update_user.NewHandler(repo, sqlite.NewDistrictRepository(db), sqlite.NewDepartmentRepository(db),
		vacations, opening, workYears, leave, hasher.NewBcryptHasher(4))
}

func updateCommand(id user.UserID) update_user.Command {
	return update_user.Command{
		Caller: admin,
		UserID: id.String(), LastName: "Петров", FirstName: "Пётр", MiddleName: "Петрович",
		BirthDate: "1991-02-03", Position: "software_engineer", HiredAt: "2020-01-01", Experience: 100,
		DepartmentCode: "nurlat_to", DistrictCode: "nurlat", WorkdayDuration: 7,
		Email: "new.mail@example.com",
	}
}

func addVacation(t *testing.T, db *sqlx.DB, id user.UserID, start, end date.Date) vacation.VacationID {
	t.Helper()

	vacationPeriod, err := vacation.NewPeriod(start, end)
	if err != nil {
		t.Fatal(err)
	}

	workYearPeriod, err := vacation.NewPeriod(date.New(2020, time.January, 1), date.New(2020, time.January, 5))
	if err != nil {
		t.Fatal(err)
	}

	v, err := vacation.NewVacation(vacation.NewVacationID(), id, vacation.KindBase, vacationPeriod, workYearPeriod)
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlite.NewVacationRepository(db).Save(context.Background(), v); err != nil {
		t.Fatalf("save vacation: %v", err)
	}
	return v.ID()
}

func TestUpdateUserChangesProfile(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := sqlite.NewUserRepository(db)
	update := newUpdateHandler(db)
	id := registerEmployee(t, db, "old@example.com", "epidemiological_supervision")
	before, err := repo.FindByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	if err := update.Handle(ctx, updateCommand(id)); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := repo.FindByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastName() != "Петров" || got.Email().Value() != "new.mail@example.com" || got.Department().Code != "nurlat_to" ||
		got.District().Code() != "nurlat" || got.ExperienceDays() != 100 || got.WorkdayDuration().Int() != 7 {
		t.Errorf("profile not updated: %+v", got)
	}
	if got.Password() != before.Password() || got.IsAdmin() || !got.IsActive() {
		t.Error("password, rights and status must not change")
	}
}

func TestUpdateUserRejectsInvalidData(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	update := newUpdateHandler(db)
	id := registerEmployee(t, db, "first@example.com", "epidemiological_supervision")
	registerEmployee(t, db, "taken@example.com", "epidemiological_supervision")

	tests := map[string]func(*update_user.Command){
		"чужой e-mail":            func(c *update_user.Command) { c.Email = "Taken@example.com" },
		"отдел другого теротдела": func(c *update_user.Command) { c.DepartmentCode = "buinsk_to" },
		"неизвестный отдел":       func(c *update_user.Command) { c.DepartmentCode = "missing" },
		"пустое отчество":         func(c *update_user.Command) { c.MiddleName = "" },
		"отрицательный стаж":      func(c *update_user.Command) { c.Experience = -1 },
		"рабочий день":            func(c *update_user.Command) { c.WorkdayDuration = 9 },
		"дата приёма":             func(c *update_user.Command) { c.HiredAt = "не дата" },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := updateCommand(id)
			change(&cmd)
			if err := update.Handle(ctx, cmd); !errors.Is(err, update_user.ErrInvalidInput) {
				t.Errorf("err = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestUpdateUserKeepsOwnEmailInAnyCase(t *testing.T) {
	db := openTestDB(t)
	update := newUpdateHandler(db)
	id := registerEmployee(t, db, "same@example.com", "epidemiological_supervision")
	cmd := updateCommand(id)
	cmd.Email = "SAME@example.com"
	if err := update.Handle(context.Background(), cmd); err != nil {
		t.Fatalf("update: %v", err)
	}
}

func TestUpdateUserHiredDateLockedByActiveVacation(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	update := newUpdateHandler(db)
	id := registerEmployee(t, db, "hired@example.com", "epidemiological_supervision")

	cmd := updateCommand(id)
	cmd.HiredAt = "2020-02-01"
	if err := update.Handle(ctx, cmd); err != nil {
		t.Fatalf("no vacations: %v", err)
	}

	cmd.HiredAt = "2020-03-01"
	addVacation(t, db, id, date.New(2021, time.June, 1), date.New(2021, time.June, 14))
	if err := update.Handle(ctx, cmd); !errors.Is(err, update_user.ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}

	// Другие данные при неизменной дате приёма менять можно.
	cmd.HiredAt = "2020-02-01"
	cmd.LastName = "Сидоров"
	if err := update.Handle(ctx, cmd); err != nil {
		t.Fatalf("same hired date: %v", err)
	}
}

func maternityWorkYears(t *testing.T, db *sqlx.DB, id user.UserID) []struct {
	Number    int    `db:"number"`
	StartDate string `db:"start_date"`
	EndDate   string `db:"end_date"`
	Manual    int    `db:"manual"`
} {
	t.Helper()
	rows := []struct {
		Number    int    `db:"number"`
		StartDate string `db:"start_date"`
		EndDate   string `db:"end_date"`
		Manual    int    `db:"manual"`
	}{}
	if err := db.Select(&rows, `SELECT number, start_date, end_date, manual FROM work_years WHERE user_id = ? ORDER BY number`, id.String()); err != nil {
		t.Fatal(err)
	}
	return rows
}

// Сценарии А и Б: включение декрета приостанавливает текущий рабочий год,
// выход сдвигает его конец на дни декрета и возобновляет расчёт.
func TestUpdateUserMaternityLifecycle(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := sqlite.NewUserRepository(db)
	update := newUpdateHandler(db)
	leave := leavecalc.NewService(repo, sqlite.NewVacationRepository(db), sqlite.NewShiftRepository(db),
		sqlite.NewCalendarDayRepository(db), sqlite.NewOpeningUsageRepository(db), sqlite.NewWorkYearRepository(db),
		vacation.NewWorkYearCalculator())
	id := registerEmployee(t, db, "maternity@example.com", "epidemiological_supervision")

	today := time.Now().UTC()
	todayISO := today.Format("2006-01-02")

	// Сценарий А: включение декрета с датой начала по умолчанию (сегодня).
	cmd := updateCommand(id)
	cmd.InMaternity = true
	cmd.MaternityDate = todayISO
	if err := update.Handle(ctx, cmd); err != nil {
		t.Fatalf("enable maternity: %v", err)
	}
	u, err := repo.FindByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !u.IsInMaternity() {
		t.Fatal("maternity flag not saved")
	}
	ms, ok := u.MaternityStartDate()
	if !ok || ms.Format("2006-01-02") != todayISO {
		t.Fatalf("maternity start = %v, want %s", ms, todayISO)
	}

	// Расчёт ограничен датой декрета: последний год приостановлен с этой даты,
	// годы после неё не генерируются.
	snap, err := leave.Load(ctx, u, vacation.DateOf(today), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Stats) == 0 {
		t.Fatal("no work years")
	}
	last := snap.Stats[len(snap.Stats)-1]
	if !last.Suspended {
		t.Fatal("current work year must be suspended")
	}
	if !last.SuspendedAt.Equal(ms.Truncate(24 * time.Hour)) {
		t.Fatalf("suspendedAt = %v, want %v", last.SuspendedAt, ms)
	}
	if !ms.Before(last.To) {
		t.Fatalf("maternity start must fall inside suspended year, To = %v", last.To)
	}
	// Общий стаж выслуги не останавливается: считается до текущей даты.
	if got := u.Experience(); got.TotalDays <= 0 {
		t.Fatalf("experience must keep counting, got %v", got)
	}

	// Сценарий Б: выход из декрета. Авторасчёт формы: календарные дни между датой
	// начала декрета и датой выхода прибавляются к прежнему концу приостановленного
	// года; результат подставляется в «Новая дата окончания текущего рабочего года».
	returnDate := today.AddDate(0, 0, 5)
	currentYearStart := vacation.DateOf(time.Date(today.Year(), time.January, 1, 0, 0, 0, 0, time.UTC))
	oldEnd := currentYearStart.Time().AddDate(1, 0, -1) // последний день текущего года
	days := int(returnDate.Truncate(24*time.Hour).Sub(ms.Truncate(24*time.Hour)).Hours() / 24)
	newEnd := oldEnd.AddDate(0, 0, days)

	cmd = updateCommand(id)
	cmd.InMaternity = false
	cmd.ReturnDate = returnDate.Format("2006-01-02")
	cmd.NewYearEnd = newEnd.Format("2006-01-02")
	if err := update.Handle(ctx, cmd); err != nil {
		t.Fatalf("disable maternity: %v", err)
	}
	u, err = repo.FindByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if u.IsInMaternity() {
		t.Fatal("maternity flag must be cleared")
	}
	if _, ok := u.MaternityStartDate(); ok {
		t.Fatal("maternity start date must be cleared")
	}

	// Новый конец приостановленного года зафиксирован в work_years (manual = 1).
	rows := maternityWorkYears(t, db, id)
	var found bool
	for _, r := range rows {
		if r.Manual == 1 {
			found = true
			if r.StartDate != currentYearStart.ISO() || r.EndDate != newEnd.Format("2006-01-02") {
				t.Fatalf("manual year %s..%s, want %s..%s", r.StartDate, r.EndDate, currentYearStart.ISO(), newEnd.Format("2006-01-02"))
			}
			if r.Number != len(rows) {
				t.Fatalf("manual year number = %d, want %d (последний)", r.Number, len(rows))
			}
		}
	}
	if !found {
		t.Fatal("manual work year end not saved")
	}

	// Расчёт возобновился: последний год не приостановлен и начинается
	// на другой день после новой сдвинутой даты окончания.
	snap, err = leave.Load(ctx, u, vacation.DateOf(newEnd.AddDate(0, 0, 60)), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Stats) == 0 {
		t.Fatal("no work years after return")
	}
	last = snap.Stats[len(snap.Stats)-1]
	if last.Suspended {
		t.Fatal("work year must not be suspended after return")
	}
	if !last.From.Equal(newEnd.AddDate(0, 0, 1)) {
		t.Fatalf("calculation must resume from %v, got %v", newEnd.AddDate(0, 0, 1), last.From)
	}
}

func TestUpdateUserMaternityValidation(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	update := newUpdateHandler(db)
	id := registerEmployee(t, db, "maternity2@example.com", "epidemiological_supervision")

	today := time.Now().UTC()

	enable := func(t *testing.T) {
		t.Helper()
		on := updateCommand(id)
		on.InMaternity = true
		on.MaternityDate = today.Format("2006-01-02")
		if err := update.Handle(ctx, on); err != nil {
			t.Fatalf("enable: %v", err)
		}
	}

	tests := map[string]func(*update_user.Command){
		"включение без даты": func(c *update_user.Command) {
			c.InMaternity = true
		},
		"некорректная дата начала": func(c *update_user.Command) {
			c.InMaternity = true
			c.MaternityDate = "не дата"
		},
		"дата начала в будущем": func(c *update_user.Command) {
			c.InMaternity = true
			c.MaternityDate = today.AddDate(0, 0, 1).Format("2006-01-02")
		},
		"дата начала до приёма": func(c *update_user.Command) {
			c.InMaternity = true
			c.MaternityDate = "2019-12-31"
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := updateCommand(id)
			change(&cmd)
			if err := update.Handle(ctx, cmd); !errors.Is(err, update_user.ErrInvalidInput) {
				t.Errorf("err = %v, want ErrInvalidInput", err)
			}
		})
	}

	// Выход: дата окончания обязательна и не может быть раньше начала года.
	enable(t)
	cmd := updateCommand(id)
	cmd.InMaternity = false
	if err := update.Handle(ctx, cmd); !errors.Is(err, update_user.ErrInvalidInput) {
		t.Errorf("err = %v, want ErrInvalidInput (нет новой даты окончания)", err)
	}
	cmd.NewYearEnd = "2020-06-01"
	if err := update.Handle(ctx, cmd); !errors.Is(err, update_user.ErrInvalidInput) {
		t.Errorf("err = %v, want ErrInvalidInput (конец раньше начала года)", err)
	}
}

func TestApproveScheduleFiltersByDepartment(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	vacations := sqlite.NewVacationRepository(db)
	approve := approve_schedule.NewHandler(sqlite.NewUserRepository(db), vacations)

	inside := registerEmployee(t, db, "inside@example.com", "epidemiological_supervision")
	outside := registerEmployee(t, db, "outside@example.com", "food_hygiene_supervision")
	start, end := date.New(2027, time.June, 1), date.New(2027, time.June, 14)
	insideVacation := addVacation(t, db, inside, start, end)
	outsideVacation := addVacation(t, db, outside, start, end)

	res, err := approve.Handle(ctx, approve_schedule.Command{Year: 2027, DistrictCode: "kazan", DepartmentCode: "epidemiological_supervision", Caller: admin})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if res.Approved != 1 {
		t.Errorf("approved = %d, want 1", res.Approved)
	}
	if v, err := vacations.FindByID(ctx, inside, insideVacation); err != nil || v.Status() != vacation.StatusApproved {
		t.Errorf("vacation in department: %v, %v", v, err)
	}
	if v, err := vacations.FindByID(ctx, outside, outsideVacation); err != nil || v.Status() != vacation.StatusDraft {
		t.Errorf("vacation in other department must stay draft: %v, %v", v, err)
	}
}
