package send_vacation_reminders_test

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/commands/vacation/send_vacation_reminders"
	"github.com/handsome-red/vacation-calculation/internal/domain/date"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/mailer"
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/persistence/sqlite"
)

func TestMessage(t *testing.T) {
	today := date.New(2026, time.October, 29)
	subject, body := send_vacation_reminders.Message("Пётр", "Александрович", date.New(2026, time.November, 26), date.New(2026, time.December, 9), today)

	if subject != "Напоминание о начале отпуска с 26.11.2026" {
		t.Errorf("subject = %q", subject)
	}
	for _, want := range []string{
		"Здравствуйте, Пётр Александрович!",
		"с 26.11.2026 по 09.12.2026",
		"осталось 28 календарных дней",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q:\n%s", want, body)
		}
	}
}

func TestHRMessage(t *testing.T) {
	today := date.New(2026, time.October, 29)
	subject, body := send_vacation_reminders.HRMessage(send_vacation_reminders.Employee{
		FullName: "Иванов Пётр Александрович", Initials: "Иванов П.А.", Position: "Инженер-программист",
		Department: "Отдел эпидемиологического надзора", District: "г. Казань", Email: "petr@example.com",
	}, date.New(2026, time.November, 26), date.New(2026, time.December, 9), today)

	if subject != "Отпуск сотрудника Иванов П.А. с 26.11.2026" {
		t.Errorf("subject = %q", subject)
	}
	for _, want := range []string{
		"Сотрудник: Иванов Пётр Александрович",
		"Должность: Инженер-программист",
		"Период отпуска: с 26.11.2026 по 09.12.2026",
		"осталось 28 календарных дней",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q:\n%s", want, body)
		}
	}
}

func TestPlural(t *testing.T) {
	for n, want := range map[int]string{1: "день", 2: "дня", 5: "дней", 11: "дней", 21: "день", 22: "дня", 28: "дней"} {
		if got := send_vacation_reminders.Plural(n, "день", "дня", "дней"); got != want {
			t.Errorf("plural(%d) = %q, want %q", n, got, want)
		}
	}
}

type testLogger struct{ t *testing.T }

func (l testLogger) Debug(_ context.Context, msg string, args ...any) { l.t.Log("DEBUG:", msg, args) }
func (l testLogger) Info(_ context.Context, msg string, args ...any)  { l.t.Log("INFO:", msg, args) }
func (l testLogger) Warn(_ context.Context, msg string, args ...any)  { l.t.Log("WARN:", msg, args) }
func (l testLogger) Error(_ context.Context, msg string, args ...any) { l.t.Log("ERROR:", msg, args) }

func TestSendRealEmailToSelf(t *testing.T) {
	host := os.Getenv("TEST_SMTP_HOST")
	if host == "" {
		t.Skip("пропущено: задайте TEST_SMTP_HOST для отправки реального тестового письма")
	}

	port, _ := strconv.Atoi(os.Getenv("TEST_SMTP_PORT"))
	if port == 0 {
		port = 465
	}
	username := os.Getenv("TEST_SMTP_USERNAME")
	password := os.Getenv("TEST_SMTP_PASSWORD")
	toEmail := os.Getenv("TEST_TO_EMAIL")

	ctx := context.Background()
	db, err := sqlite.NewDB(ctx, sqlite.Config{Path: ":memory:"}, testLogger{t: t})

	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	defer db.Close()

	// Создаём сотрудника через SQL, чтобы не зависеть от всех полей конструктора domain/user
	uid := user.GenerateUserID()
	now := time.Now()
	startTime := now.AddDate(0, 0, 16)
	endTime := startTime.AddDate(0, 0, 13)

	start := date.New(startTime.Year(), startTime.Month(), startTime.Day())
	end := date.New(endTime.Year(), endTime.Month(), endTime.Day())

	_, err = db.ExecContext(ctx, `
		INSERT INTO districts (code, title, is_active) VALUES ('DIST', 'Тестовый район', 1);
		INSERT INTO departments (code, title, is_active, district_code) VALUES ('DEP', 'Тестовый отдел', 1, 'DIST');
	`)
	if err != nil {
		t.Fatalf("insert refs: %v", err)
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, status, last_name, first_name, middle_name, birth_date, position, hired_at, department_code, district_code, email, password)
		VALUES (?, 'ACTIVE', 'Тестов', 'Иван', 'Иванович', '1990-01-01', 'specialist_expert', '2020-01-01', 'DEP', 'DIST', ?, 'hash')
	`, uid.String(), toEmail)

	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	_, err = db.ExecContext(ctx, `ALTER TABLE vacations ADD COLUMN work_year_end TEXT`)
	if err != nil {
		t.Fatalf("alter vacations: %v", err)
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO vacations (id, user_id, start_date, end_date, kind, work_year_start, work_year_end, status)
		VALUES (?, ?, ?, ?, 'base', '2026-01-01', '2026-12-31', 'APPROVED')
	`, vacation.GenerateVacationID().String(), uid.String(), start.ISO(), end.ISO())

	if err != nil {
		t.Fatalf("insert vacation: %v", err)
	}

	smtpMailer, err := mailer.NewSMTPMailer(mailer.Config{
		Host:     host,
		Port:     port,
		Username: username,
		Password: password,
		From:     username,
		FromName: "Калькулятор отпусков (Тест)",
		TLSMode:  mailer.TLSModeSSL, // если порт 465; для порта 587 укажите mailer.TLSModeSTARTTLS
	})
	if err != nil {
		t.Fatalf("smtp mailer: %v", err)
	}

	h := send_vacation_reminders.NewHandler(
		sqlite.NewVacationRepository(db),
		sqlite.NewUserRepository(db),
		sqlite.NewReminderRepository(db),
		smtpMailer,
		[]string{toEmail},
		testLogger{t: t},
	)

	res, err := h.Handle(ctx, now)
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	t.Logf("Отправлено писем: %d, ошибок: %d", res.Sent, res.Failed)
}
