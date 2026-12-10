package main

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const (
	StatusApproved         = "APPROVED"
	ShiftKindParentalLeave = "parental_leave"
)

type csvRow map[string]string

type rawOrder struct {
	vnut    string
	dataNP  string
	dataKP  string
	vidOtp  string
	dataN   string
	dataK   string
	dnVS    int
	dnVSDop int
	dnK1    int
	iskl    string
	vcod    string
	lineNum int
}

func main() {
	dbPath := flag.String("db", "data/vacations.db", "Путь к SQLite базе данных")
	lichPath := flag.String("lich", "/mnt/share/lich_export.csv", "Путь к lich_export.csv")
	otpPath := flag.String("otp", "/mnt/share/otp_export.csv", "Путь к otp_export.csv")
	cleanDB := flag.Bool("clean", false, "Очистить таблицы vacations, shifts и work_years перед импортом")
	dryRun := flag.Bool("dry-run", false, "Тестовый запуск без сохранения изменений в БД")
	flag.Parse()

	db, err := sql.Open("sqlite", *dbPath)
	if err != nil {
		log.Fatalf("Ошибка открытия БД: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec("PRAGMA foreign_keys = ON;"); err != nil {
		log.Fatalf("Ошибка PRAGMA foreign_keys: %v", err)
	}

	fioToUserID, err := loadUsers(db)
	if err != nil {
		log.Fatalf("Ошибка загрузки users: %v", err)
	}
	log.Printf("Загружено пользователей из БД: %d", len(fioToUserID))

	vnutToUserID, warnings, err := mapEmployees(*lichPath, fioToUserID)
	if err != nil {
		log.Fatalf("Ошибка чтения %s: %v", *lichPath, err)
	}
	log.Printf("Сопоставлено карточек сотрудников (VNUT_N -> user_id): %d", len(vnutToUserID))

	orders, err := readOrders(*otpPath)
	if err != nil {
		log.Fatalf("Ошибка чтения %s: %v", *otpPath, err)
	}
	log.Printf("Прочитано строк приказов из CSV: %d", len(orders))

	tx, err := db.Begin()
	if err != nil {
		log.Fatalf("Ошибка старта транзакции: %v", err)
	}
	defer func() {
		if *dryRun {
			_ = tx.Rollback()
		}
	}()

	if err := seedHolidays(tx, 2005, 2027); err != nil {
		_ = tx.Rollback()
		log.Fatalf("Ошибка заполнения календаря праздников: %v", err)
	}

	holidays, err := loadHolidaysTx(tx)
	if err != nil {
		_ = tx.Rollback()
		log.Fatalf("Ошибка чтения праздников из БД: %v", err)
	}
	log.Printf("Активных праздничных дней в календаре: %d", len(holidays))

	if *cleanDB {
		tables := []string{"vacation_transfers", "vacation_reminders", "vacations", "shifts", "work_years"}
		for _, tbl := range tables {
			if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
				_ = tx.Rollback()
				log.Fatalf("Ошибка очистки таблицы %s: %v", tbl, err)
			}
		}
		log.Println("Таблицы отпусков, декретов и рабочих годов очищены (work_years будет пересчитан сервером).")
	}

	var (
		addedShifts    int
		addedVacations int
		skippedDup     int
	)

	for _, ord := range orders {
		if strings.EqualFold(ord.iskl, "T") {
			continue
		}

		userID, ok := vnutToUserID[ord.vnut]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("[OTP строка %d] VNUT_N=%s не сопоставлен с users в БД", ord.lineNum, ord.vnut))
			continue
		}

		vidLower := strings.ToLower(ord.vidOtp)

		// ВЕТКА А: Декреты -> shifts
		if strings.Contains(vidLower, "по ух.за реб") || strings.Contains(vidLower, "по берем") {
			if ord.dataN == "" {
				warnings = append(warnings, fmt.Sprintf("[OTP строка %d] Пропущен декрет (VNUT_N=%s): нет DATA_N", ord.lineNum, ord.vnut))
				continue
			}
			if ord.dataK != "" && ord.dataN > ord.dataK {
				warnings = append(warnings, fmt.Sprintf("[OTP строка %d] Пропущен декрет (VNUT_N=%s): DATA_N (%s) > DATA_K (%s)", ord.lineNum, ord.vnut, ord.dataN, ord.dataK))
				continue
			}

			var exists int
			_ = tx.QueryRow(`SELECT COUNT(1) FROM shifts WHERE user_id = ? AND kind = ? AND date_from = ?`,
				userID, ShiftKindParentalLeave, ord.dataN).Scan(&exists)
			if exists > 0 {
				skippedDup++
				continue
			}

			var dateTo sql.NullString
			if ord.dataK != "" {
				dateTo = sql.NullString{String: ord.dataK, Valid: true}
			}

			if _, err := tx.Exec(`INSERT INTO shifts (user_id, kind, date_from, date_to) VALUES (?, ?, ?, ?)`,
				userID, ShiftKindParentalLeave, ord.dataN, dateTo); err != nil {
				_ = tx.Rollback()
				log.Fatalf("Ошибка вставки в shifts (строка %d): %v", ord.lineNum, err)
			}
			addedShifts++
			continue
		}

		// ВЕТКА Б: Отпуска -> vacations
		if ord.dataN == "" || ord.dataK == "" {
			continue
		}

		if ord.dataN > ord.dataK {
			warnings = append(warnings, fmt.Sprintf("[OTP строка %d] Пропущен отпуск (VNUT_N=%s): DATA_N (%s) > DATA_K (%s)", ord.lineNum, ord.vnut, ord.dataN, ord.dataK))
			continue
		}

		// Гарантируем ненулевой рабочий период [wyStart, wyEnd]
		wyStart := ord.dataNP
		if wyStart == "" {
			wyStart = ord.dataN
		}
		wyEnd := ord.dataKP
		if wyEnd == "" || wyEnd < wyStart {
			if tStart, err := time.Parse("2006-01-02", wyStart); err == nil {
				wyEnd = tStart.AddDate(1, 0, -1).Format("2006-01-02")
			} else {
				wyEnd = ord.dataK
			}
		}

		if strings.Contains(vidLower, "без сохр") || strings.Contains(vidLower, "за свой") {
			inserted, dup, err := insertVacationRow(tx, userID, ord.dataN, ord.dataK, "unpaid", wyStart, wyEnd)
			if err != nil {
				_ = tx.Rollback()
				log.Fatalf("Ошибка вставки unpaid (строка %d): %v", ord.lineNum, err)
			}
			addedVacations += inserted
			skippedDup += dup
			continue
		}

		type part struct {
			kind string
			days int
		}
		var parts []part
		if ord.dnVS > 0 {
			parts = append(parts, part{"base", ord.dnVS})
		}
		if ord.dnVSDop > 0 {
			parts = append(parts, part{"irregular", ord.dnVSDop})
		}
		if ord.dnK1 > 0 {
			parts = append(parts, part{"seniority", ord.dnK1})
		}

		if len(parts) <= 1 {
			kind := "base"
			if len(parts) == 1 {
				kind = parts[0].kind
			}
			inserted, dup, err := insertVacationRow(tx, userID, ord.dataN, ord.dataK, kind, wyStart, wyEnd)
			if err != nil {
				_ = tx.Rollback()
				log.Fatalf("Ошибка вставки vacation (строка %d): %v", ord.lineNum, err)
			}
			addedVacations += inserted
			skippedDup += dup
			continue
		}

		// Собираем все непраздничные даты внутри [DATA_N, DATA_K]
		orderStart, err1 := time.Parse("2006-01-02", ord.dataN)
		orderEnd, err2 := time.Parse("2006-01-02", ord.dataK)
		if err1 != nil || err2 != nil {
			warnings = append(warnings, fmt.Sprintf("[OTP строка %d] Неверный формат дат: %q - %q", ord.lineNum, ord.dataN, ord.dataK))
			continue
		}

		var validDays []time.Time
		for d := orderStart; !d.After(orderEnd); d = d.AddDate(0, 0, 1) {
			if !holidays[d.Format("2006-01-02")] {
				validDays = append(validDays, d)
			}
		}

		// Если в интервале меньше непраздничных дней, чем частей приказа — пишем единым отпуском основного типа
		if len(validDays) < len(parts) {
			inserted, dup, err := insertVacationRow(tx, userID, ord.dataN, ord.dataK, parts[0].kind, wyStart, wyEnd)
			if err != nil {
				_ = tx.Rollback()
				log.Fatalf("Ошибка вставки vacation (строка %d): %v", ord.lineNum, err)
			}
			addedVacations += inserted
			skippedDup += dup
			continue
		}

		// Распределяем доступные дни по частям приказа строго внутри validDays
		cursor := 0
		for idx, p := range parts {
			remParts := len(parts) - idx
			remDays := len(validDays) - cursor

			take := p.days
			// Оставляем минимум по 1 дню для каждой следующей части приказа
			if take > remDays-(remParts-1) {
				take = remDays - (remParts - 1)
			}
			if idx == len(parts)-1 {
				take = remDays // Последний кусок забирает всё до конца приказа
			}

			sStr := validDays[cursor].Format("2006-01-02")
			eStr := validDays[cursor+take-1].Format("2006-01-02")
			if idx == 0 {
				sStr = ord.dataN
			}
			if idx == len(parts)-1 {
				eStr = ord.dataK
			}

			inserted, dup, err := insertVacationRow(tx, userID, sStr, eStr, p.kind, wyStart, wyEnd)
			if err != nil {
				_ = tx.Rollback()
				log.Fatalf("Ошибка вставки части отпуска (строка %d): %v", ord.lineNum, err)
			}
			addedVacations += inserted
			skippedDup += dup

			cursor += take
		}
	}

	if !*dryRun {
		if err := tx.Commit(); err != nil {
			log.Fatalf("Ошибка COMMIT: %v", err)
		}
	}

	fmt.Println("\n=== РЕЗУЛЬТАТ ИМПОРТА ===")
	if *dryRun {
		fmt.Println("РЕЖИМ DRY-RUN: Изменения в БД НЕ сохранены.")
	}
	fmt.Printf("Добавлено декретов (shifts):          %d\n", addedShifts)
	fmt.Printf("Добавлено отпусков (vacations):       %d\n", addedVacations)
	fmt.Printf("Пропущено дублей:                     %d\n", skippedDup)
	fmt.Printf("Предупреждений:                       %d\n", len(warnings))

	if len(warnings) > 0 {
		_ = os.WriteFile("import_warnings.log", []byte(strings.Join(warnings, "\n")), 0644)
		fmt.Println("Подробности сохранены в import_warnings.log")
	}
}

func seedHolidays(tx *sql.Tx, startYear, endYear int) error {
	lunarHolidays := map[string]string{
		"2005-01-20": "Курбан-байрам", "2005-11-03": "Ураза-байрам",
		"2006-01-10": "Курбан-байрам", "2006-10-23": "Ураза-байрам", "2006-12-31": "Курбан-байрам",
		"2007-10-12": "Ураза-байрам", "2007-12-20": "Курбан-байрам",
		"2008-09-30": "Ураза-байрам", "2008-12-08": "Курбан-байрам",
		"2009-09-20": "Ураза-байрам", "2009-11-27": "Курбан-байрам",
		"2010-09-09": "Ураза-байрам", "2010-11-16": "Курбан-байрам",
		"2011-08-30": "Ураза-байрам", "2011-11-06": "Курбан-байрам",
		"2012-08-19": "Ураза-байрам", "2012-10-25": "Курбан-байрам",
		"2013-08-08": "Ураза-байрам", "2013-10-15": "Курбан-байрам",
		"2014-07-28": "Ураза-байрам", "2014-10-04": "Курбан-байрам",
		"2015-07-17": "Ураза-байрам", "2015-09-24": "Курбан-байрам",
		"2016-07-05": "Ураза-байрам", "2016-09-12": "Курбан-байрам",
		"2017-06-25": "Ураза-байрам", "2017-09-01": "Курбан-байрам",
		"2018-06-15": "Ураза-байрам", "2018-08-21": "Курбан-байрам",
		"2019-06-04": "Ураза-байрам", "2019-08-11": "Курбан-байрам",
		"2020-05-24": "Ураза-байрам", "2020-07-31": "Курбан-байрам",
		"2021-05-13": "Ураза-байрам", "2021-07-20": "Курбан-байрам",
		"2022-05-02": "Ураза-байрам", "2022-07-09": "Курбан-байрам",
		"2023-04-21": "Ураза-байрам", "2023-06-28": "Курбан-байрам",
		"2024-04-10": "Ураза-байрам", "2024-06-16": "Курбан-байрам",
		"2025-03-30": "Ураза-байрам", "2025-06-06": "Курбан-байрам",
		"2026-03-20": "Ураза-байрам", "2026-05-27": "Курбан-байрам",
		"2027-03-09": "Ураза-байрам", "2027-05-16": "Курбан-байрам",
	}
	for dt, name := range lunarHolidays {
		if _, err := tx.Exec("INSERT INTO work_calendar_days (date, day_type, name) VALUES (?, 'holiday', ?) ON CONFLICT(date) DO UPDATE SET day_type = 'holiday', name = excluded.name", dt, name); err != nil {
			return err
		}
	}
	fixed := []struct {
		md   string
		name string
	}{
		{"01-01", "Новогодние каникулы"}, {"01-02", "Новогодние каникулы"},
		{"01-03", "Новогодние каникулы"}, {"01-04", "Новогодние каникулы"},
		{"01-05", "Новогодние каникулы"}, {"01-06", "Новогодние каникулы"},
		{"01-07", "Рождество Христово"}, {"01-08", "Новогодние каникулы"},
		{"02-23", "День защитника Отечества"}, {"03-08", "Международный женский день"},
		{"05-01", "Праздник Весны и Труда"}, {"05-09", "День Победы"},
		{"06-12", "День России"}, {"08-30", "День Республики Татарстан"},
		{"11-04", "День народного единства"}, {"11-06", "День Конституции Республики Татарстан"},
	}
	for y := startYear; y <= endYear; y++ {
		for _, f := range fixed {
			dt := fmt.Sprintf("%04d-%s", y, f.md)
			if _, err := tx.Exec("INSERT OR IGNORE INTO work_calendar_days (date, day_type, name) VALUES (?, 'holiday', ?)", dt, f.name); err != nil {
				return err
			}
		}
	}
	return nil
}
func loadHolidaysTx(tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.Query("SELECT date FROM work_calendar_days WHERE day_type = 'holiday'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := make(map[string]bool)
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		res[strings.TrimSpace(d)] = true
	}
	return res, rows.Err()
}
func insertVacationRow(tx *sql.Tx, userID, startDate, endDate, kind, wyStart, wyEnd string) (int, int, error) {
	var exists int
	err := tx.QueryRow("SELECT COUNT(1) FROM vacations WHERE user_id = ? AND start_date = ? AND end_date = ? AND kind = ?",
		userID, startDate, endDate, kind).Scan(&exists)
	if err != nil {
		return 0, 0, err
	}
	if exists > 0 {
		return 0, 1, nil
	}
	_, err = tx.Exec("INSERT INTO vacations (id, user_id, start_date, end_date, kind, work_year_start, work_year_end, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		uuid.NewString(), userID, startDate, endDate, kind, wyStart, wyEnd, StatusApproved)
	if err != nil {
		return 0, 0, err
	}
	return 1, 0, nil
}
func loadUsers(db *sql.DB) (map[string]string, error) {
	rows, err := db.Query("SELECT id, last_name, first_name, middle_name FROM users")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := make(map[string]string)
	for rows.Next() {
		var id, ln, fn, mn string
		if err := rows.Scan(&id, &ln, &fn, &mn); err != nil {
			return nil, err
		}
		res[normFIO(ln, fn, mn)] = id
	}
	return res, rows.Err()
}
func normFIO(last, first, middle string) string {
	clean := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		return strings.ReplaceAll(s, "ё", "е")
	}
	return strings.TrimSpace(clean(last) + " " + clean(first) + " " + clean(middle))
}
func mapEmployees(path string, fioToUserID map[string]string) (map[string]string, []string, error) {
	rows, err := parseCSV(path)
	if err != nil {
		return nil, nil, err
	}
	res := make(map[string]string)
	var warnings []string
	for i, r := range rows {
		vnut := r["VNUT_N"]
		if vnut == "" {
			continue
		}
		fio := normFIO(r["FAM"], r["IM"], r["OTCH"])
		uid, ok := fioToUserID[fio]
		if !ok {
			if r["DAT_UVOL"] != "" {
				continue
			}
			warnings = append(warnings, fmt.Sprintf("[LICH строка %d] Действующий сотрудник %q (VNUT_N=%s) не найден в таблице users БД", i+2, fio, vnut))
			continue
		}
		res[vnut] = uid
	}
	return res, warnings, nil
}
func readOrders(path string) ([]rawOrder, error) {
	rows, err := parseCSV(path)
	if err != nil {
		return nil, err
	}
	var orders []rawOrder
	for i, r := range rows {
		orders = append(orders, rawOrder{
			vnut:    r["VNUT_N"],
			dataNP:  normDate(r["DATA_NP"]),
			dataKP:  normDate(r["DATA_KP"]),
			vidOtp:  r["VID_OTP"],
			dataN:   normDate(r["DATA_N"]),
			dataK:   firstNonEmpty(normDate(r["DATA_KF"]), normDate(r["DATA_K"])),
			dnVS:    toInt(r["DN_VS"]),
			dnVSDop: toInt(r["DN_VSDOLJ"]),
			dnK1:    toInt(r["DN_VSDOP"]),
			iskl:    r["ISKL"],
			vcod:    r["VCOD"],
			lineNum: i + 2,
		})
	}
	return orders, nil
}
func parseCSV(path string) ([]csvRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw = bytes.ReplaceAll(raw, []byte{0}, []byte{})
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.Comma = ';'
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1
	headers, err := reader.Read()
	if err != nil {
		return nil, err
	}
	for i := range headers {
		headers[i] = strings.TrimSpace(strings.TrimPrefix(headers[i], "\ufeff"))
	}
	var result []csvRow
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		row := make(csvRow, len(headers))
		for i, h := range headers {
			if i < len(rec) {
				row[h] = strings.TrimSpace(rec[i])
			}
		}
		result = append(result, row)
	}
	return result, nil
}
func normDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if _, err := time.Parse("2006-01-02", s); err == nil {
		return s
	}
	if t, err := time.Parse("02.01.2006", s); err == nil {
		return t.Format("2006-01-02")
	}
	return ""
}
func toInt(s string) int {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if s == "" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
<<<<<<< HEAD
	position, err := user.NewPosition(e.Position)
	if err != nil {
		return err
	}
	workday, err := user.NewWorkdayDuration(e.WorkdayDuration)
	if err != nil {
		return err
	}
	district, err := i.districts.FindByCode(ctx, e.District)
	if err != nil {
		return err
	}
	departments, err := i.departments.List(ctx)
	if err != nil {
		return err
	}
	department := user.Department{}
	for _, d := range departments {
		if d.Code == e.Department {
			department = d
		}
	}
	if department.Code == "" {
		return fmt.Errorf("неизвестный отдел %q", e.Department)
	}
	email := u.Email()
	if e.Email != "" {
		if email, err = user.NewEmail(e.Email); err != nil {
			return err
		}
	}
	if err := u.UpdateProfile(user.Profile{
		LastName: e.LastName, FirstName: e.FirstName, MiddleName: e.MiddleName, BirthDate: birth,
		Position: position, HiredAt: hired, ExperienceDays: e.Experience, Department: department,
		District: district, WorkdayDuration: workday, Email: email, InMarernity: u.IsInvalid(),
	}); err != nil {
		return err
	}
	passwordNote := "пароль без изменений"
	if e.Password != "" {
		hash, err := i.hasher.HashPassword(ctx, e.Password)
		if err != nil {
			return err
		}
		if err := u.ChangePassword(user.NewPasswordFromHash(hash)); err != nil {
			return err
		}
		passwordNote = "пароль заменён"
	}
	fmt.Fprintf(i.report, "ОБНОВЛЁН %s %s %s | %s | %s, права без изменений\n", e.LastName, e.FirstName, e.MiddleName, email.Value(), passwordNote)
	return i.users.Save(ctx, u)
=======
	return int(f)
>>>>>>> 3428928 (add tests)
}

func firstNonEmpty(a, b string) string { if a != "" { return a }; return b }
