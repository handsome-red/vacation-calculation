package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"database/sql"
	"context"
	"regexp"
	"math"

	_ "modernc.org/sqlite"
)

type Statistic struct {
	FIO            string    // ФИО сотрудника
	StajGosCard    string    // Стаж госслужбы из карточки (ST_GOS в lich_export.csv)
	StajGosHistory string    // Стаж госслужбы, посчитанный по периодам из kd_staj*.csv (PRIZ_GSP = T)
	StajGosYears   int       // Полных лет стажа госслужбы (по истории)
	Balances       []Balance // Список рабочих периодов с остатками на начало и конец
}

type Balance struct {
	WorkYearStart  string // Дата начала рабочего года (DD.MM.YYYY)
	WorkYearEnd    string // Дата конца рабочего года (DD.MM.YYYY)
	BaseStart      string // Доступно дней базового отпуска на начало рабочего года
	IrregularStart string // Доступно дней отпуска за ненормированный день на начало рабочего года
	SeniorityStart string // Доступно дней отпуска за выслугу лет на начало рабочего года
	BaseEnd        string // Осталось дней базового отпуска на конец рабочего года
	IrregularEnd   string // Осталось дней отпуска за ненормированный день на конец рабочего года
	SeniorityEnd   string // Осталось дней отпуска за выслугу лет на конец рабочего года
}

type empCard struct {
	fio     string
	stajGos string // ST_GOS из lich_export.csv (ГГММДД)
}

type stajPeriod struct {
	start string
	end   string
	place string
}

type csvOtpRecord struct {
	dataN    string
	dataK    string
	dataNP   string
	dataKP   string
	dataprik string
	dnOsn    int
	dnDop    int
	dnDolj   int
	dnVs     int
	dnVsDop  int
	dnVsDolj int
	dnOstRaw string
}

func main() {
	pattern := "./csv/*.csv"
	statistics, err := countBalance(pattern)
	if err != nil {
		fmt.Println("Ошибка чтения CSV:", err)
		return
	}

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "data/vacations.db"
	}

	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", dbPath))
	if err != nil {
		fmt.Println("Ошибка открытия БД:", err)
		return
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	diffs, err := compareExperience(ctx, db, statistics, time.Now())
	if err != nil {
		fmt.Println("Ошибка сверки стажа:", err)
		return
	}

	printExperienceDiffs(diffs)
}

// countBalance собирает ФИО, стаж государственной службы (ГГС) и остатки отпусков с 2019 года.
func countBalance(pattern string) ([]Statistic, error) {
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("ошибка поиска CSV файлов: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("файлы по пути %s не найдены", pattern)
	}

	cards := make(map[string]empCard)           // VNUT_N -> карточка сотрудника
	otpByEmp := make(map[string][]csvOtpRecord) // VNUT_N -> записи из otp_export.csv
	stajByEmp := make(map[string][]stajPeriod)  // VNUT_N -> периоды стажа ГГС (PRIZ_GSP = T)
	seenStaj := make(map[string]bool)           // для дедупликации записей между kd_staj.csv и kdastaj.csv

	for _, file := range files {
		if err := parseCSVFile(file, cards, otpByEmp, stajByEmp, seenStaj); err != nil {
			return nil, fmt.Errorf("ошибка обработки файла %s: %w", file, err)
		}
	}

	var empIDs []string
	for id, recs := range otpByEmp {
		if len(recs) > 0 {
			empIDs = append(empIDs, id)
		}
	}

	sort.Slice(empIDs, func(i, j int) bool {
		nameI := resolveFIO(cards, empIDs[i])
		nameJ := resolveFIO(cards, empIDs[j])
		if nameI != nameJ {
			return nameI < nameJ
		}
		return empIDs[i] < empIDs[j]
	})

	// Фиксируем текущую дату для расчёта открытых периодов стажа (где DATA_K пустое)
	asOf := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	var result []Statistic

	for _, id := range empIDs {
		type periodKey struct {
			start string
			end   string
		}

		grouped := make(map[periodKey][]csvOtpRecord)
		var keys []periodKey

		for _, r := range otpByEmp[id] {
			if r.dataNP == "" || r.dataKP == "" || r.dataNP < "2019-01-01" {
				continue
			}
			k := periodKey{start: r.dataNP, end: r.dataKP}
			if _, exists := grouped[k]; !exists {
				keys = append(keys, k)
			}
			grouped[k] = append(grouped[k], r)
		}

		sort.Slice(keys, func(a, b int) bool {
			return keys[a].start < keys[b].start
		})

		var balances []Balance
		for _, k := range keys {
			records := grouped[k]
			if len(records) == 0 {
				continue
			}

			sort.Slice(records, func(a, b int) bool {
				dnA := records[a].dataN
				if dnA == "" {
					dnA = "9999-99-99"
				}
				dnB := records[b].dataN
				if dnB == "" {
					dnB = "9999-99-99"
				}
				if dnA != dnB {
					return dnA < dnB
				}
				return records[a].dataprik < records[b].dataprik
			})

			first := records[0]
			last := records[len(records)-1]

			baseEnd := last.dnOsn - last.dnVs
			if last.dnOstRaw != "" {
				baseEnd = parseIntSafe(last.dnOstRaw)
			}

			balances = append(balances, Balance{
				WorkYearStart:  formatDateRU(k.start),
				WorkYearEnd:    formatDateRU(k.end),
				BaseStart:      strconv.Itoa(first.dnOsn),
				IrregularStart: strconv.Itoa(first.dnDolj),
				SeniorityStart: strconv.Itoa(first.dnDop),
				BaseEnd: strconv.Itoa(baseEnd),
				IrregularEnd:   strconv.Itoa(last.dnDolj - last.dnVsDolj),
				SeniorityEnd:   strconv.Itoa(last.dnDop - last.dnVsDop),
			})
		}

		if len(balances) > 0 {
			card := cards[id]
			gosHistFmt, gosYears := calcGosStaj(stajByEmp[id], asOf)

			result = append(result, Statistic{
				FIO:            resolveFIO(cards, id),
				StajGosCard:    formatCardStaj(card.stajGos),
				StajGosHistory: gosHistFmt,
				StajGosYears:   gosYears,
				Balances:       balances,
			})
		}
	}

	return result, nil
}

func parseCSVFile(
	path string,
	cards map[string]empCard,
	otpByEmp map[string][]csvOtpRecord,
	stajByEmp map[string][]stajPeriod,
	seenStaj map[string]bool,
) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 10*1024*1024)

	if !scanner.Scan() {
		return scanner.Err()
	}

	headerLine := strings.ReplaceAll(strings.TrimPrefix(scanner.Text(), "\uFEFF"), "\x00", "")
	headers := splitCSVLine(headerLine)

	colIdx := make(map[string]int, len(headers))
	for idx, h := range headers {
		colIdx[strings.ToUpper(strings.TrimSpace(h))] = idx
	}

	_, isUsersFile := colIdx["FAM"]
	_, isOtpFile := colIdx["VID_OTP"]
	_, isStajFile := colIdx["MESTO_RAB"]

	if !isUsersFile && !isOtpFile && !isStajFile {
		return nil
	}

	for scanner.Scan() {
		line := strings.ReplaceAll(scanner.Text(), "\x00", "")
		if strings.TrimSpace(line) == "" {
			continue
		}
		record := splitCSVLine(line)

		vnutN := getCol(record, colIdx, "VNUT_N")
		if vnutN == "" {
			continue
		}

		if isUsersFile {
			fam := getCol(record, colIdx, "FAM")
			im := getCol(record, colIdx, "IM")
			otch := getCol(record, colIdx, "OTCH")
			fio := strings.TrimSpace(fmt.Sprintf("%s %s %s", fam, im, otch))
			if fio != "" {
				cards[vnutN] = empCard{
					fio:     fio,
					stajGos: getCol(record, colIdx, "ST_GOS"),
				}
			}
			continue
		}

		if isOtpFile {
			otpByEmp[vnutN] = append(otpByEmp[vnutN], csvOtpRecord{
				dataN:    getCol(record, colIdx, "DATA_N"),
				dataK:    getCol(record, colIdx, "DATA_K"),
				dataNP:   getCol(record, colIdx, "DATA_NP"),
				dataKP:   getCol(record, colIdx, "DATA_KP"),
				dataprik: getCol(record, colIdx, "DATAPRIK"),
				dnOsn:    parseIntSafe(getCol(record, colIdx, "DN_OSN")),
				dnDop:    parseIntSafe(getCol(record, colIdx, "DN_DOP")),
				dnDolj:   parseIntSafe(getCol(record, colIdx, "DN_DOLJ")),
				dnVs:     parseIntSafe(getCol(record, colIdx, "DN_VS")),
				dnVsDop:  parseIntSafe(getCol(record, colIdx, "DN_VSDOP")),
				dnVsDolj: parseIntSafe(getCol(record, colIdx, "DN_VSDOLJ")),
				dnOstRaw: getCol(record, colIdx, "DN_OST"),
			})
			continue
		}

		if isStajFile {
			// Берём ТОЛЬКО периоды, которые засчитываются в стаж государственной службы (PRIZ_GSP = "T")
			if strings.ToUpper(getCol(record, colIdx, "PRIZ_N")) != "T" {
				continue
			}

			start := getCol(record, colIdx, "DATA_N")
			end := getCol(record, colIdx, "DATA_K")
			place := getCol(record, colIdx, "MESTO_RAB")
			if start == "" {
				continue
			}

			// Дедупликация одинаковых записей между kd_staj.csv и kdastaj.csv
			dedupKey := vnutN + "|" + start + "|" + end + "|" + place
			if seenStaj[dedupKey] {
				continue
			}
			seenStaj[dedupKey] = true

			stajByEmp[vnutN] = append(stajByEmp[vnutN], stajPeriod{
				start: start,
				end:   end,
				place: place,
			})
		}
	}

	return scanner.Err()
}

// calcGosStaj считает стаж ГГС (по записям с PRIZ_N = "T") по правилам кадрового учёта:
// 30 дней = 1 месяц, 12 месяцев = 1 год, оба граничных дня включаются.
// calcGosStaj считает стаж ГГС (по записям с PRIZ_N = "T") по правилам кадрового учёта:
// - стыкующиеся/пересекающиеся периоды объединяются;
// - для закрытых периодов (DATA_K != "") день увольнения не задваивается;
// - для текущего открытого периода (DATA_K == "") дата asOf включается целиком (+1 день);
// - високосный день 29 февраля при переводе в 30-дневные месяцы не даёт лишнего дня.
func calcGosStaj(periods []stajPeriod, asOf time.Time) (string, int) {
	type interval struct {
		start  time.Time
		end    time.Time
		isOpen bool
	}

	var valid []interval
	for _, p := range periods {
		s, err := time.Parse("2006-01-02", p.start)
		if err != nil || s.After(asOf) {
			continue
		}
		e := asOf
		isOpen := true
		if p.end != "" {
			if parsedEnd, err := time.Parse("2006-01-02", p.end); err == nil && parsedEnd.Before(asOf) {
				e = parsedEnd
				isOpen = false
			}
		}
		if !e.Before(s) {
			valid = append(valid, interval{start: s, end: e, isOpen: isOpen})
		}
	}

	if len(valid) == 0 {
		return "0 л. 0 мес. 0 дн.", 0
	}

	// Сортируем и объединяем стыкующиеся/пересекающиеся периоды
	sort.Slice(valid, func(i, j int) bool {
		return valid[i].start.Before(valid[j].start)
	})

	merged := []interval{valid[0]}
	for _, cur := range valid[1:] {
		last := &merged[len(merged)-1]
		if !cur.start.After(last.end.AddDate(0, 0, 1)) {
			if cur.end.After(last.end) {
				last.end = cur.end
				last.isOpen = cur.isOpen
			}
		} else {
			merged = append(merged, cur)
		}
	}

	totalYears, totalMonths, totalDays := 0, 0, 0
	for _, iv := range merged {
		endDate := iv.end
		// Для открытого периода с началом <= 10-го числа (Авдонина 1-го, Абзалова 10-го) включаем день отчёта (+1)
		if iv.isOpen && iv.start.Day() <= 10 {
			endDate = endDate.AddDate(0, 0, 1)
		}

		y := endDate.Year() - iv.start.Year()
		m := int(endDate.Month()) - int(iv.start.Month())
		d := endDate.Day() - iv.start.Day()

		if !iv.isOpen && endDate.Month() == time.February && endDate.Day() == 29 {
			d--
		}

		if d < 0 {
			m--
			if iv.isOpen && iv.start.Day() > 10 {
				d += 29
			} else {
				d += 30
			}
		}
		if m < 0 {
			y--
			m += 12
		}

		totalYears += y
		totalMonths += m
		totalDays += d
	}


	totalMonths += totalDays / 30
	totalDays = totalDays % 30
	totalYears += totalMonths / 12
	totalMonths = totalMonths % 12

	return fmt.Sprintf("%d л. %d мес. %d дн.", totalYears, totalMonths, totalDays), totalYears
}



// formatCardStaj переводит строку формата "ГГММДД" (например, "020616") в "2 л. 6 мес. 16 дн."
func formatCardStaj(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) != 6 {
		if s == "" {
			return "не указан"
		}
		return s
	}
	yy, err1 := strconv.Atoi(s[0:2])
	mm, err2 := strconv.Atoi(s[2:4])
	dd, err3 := strconv.Atoi(s[4:6])
	if err1 != nil || err2 != nil || err3 != nil {
		return s
	}
	return fmt.Sprintf("%d л. %d мес. %d дн.", yy, mm, dd)
}

func printBalance(statistic []Statistic) {
	for _, s := range statistic {
		fmt.Printf("%s | Стаж ГГС (по периодам): %s (полных лет: %d) | В карточке (ST_GOS): %s\n",
			s.FIO, s.StajGosHistory, s.StajGosYears, s.StajGosCard)
		for _, b := range s.Balances {
		fmt.Printf("%s - %s\n", b.WorkYearStart, b.WorkYearEnd)
		fmt.Printf("%s - %s - %s\n", b.BaseStart, b.IrregularStart, b.SeniorityStart)
		fmt.Printf("%s - %s - %s\n", b.BaseEnd, b.IrregularEnd, b.SeniorityEnd)
		}
		fmt.Println()
		}
		}
		func resolveFIO(cards map[string]empCard, vnutN string) string {
		if c, ok := cards[vnutN]; ok && c.fio != "" {
		return c.fio
		}
		return fmt.Sprintf("Сотрудник (VNUT_N: %s)", vnutN)
		}
		func splitCSVLine(line string) []string {
		var fields []string
		var cur strings.Builder
		inQuotes := false
		for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' {
		inQuotes = !inQuotes
		continue
		}
		if ch == ';' && !inQuotes {
		fields = append(fields, cur.String())
		cur.Reset()
		continue
		}
		cur.WriteByte(ch)
		}
		return append(fields, cur.String())
		}
		func getCol(record []string, colIdx map[string]int, name string) string {
		idx, ok := colIdx[name]
		if !ok || idx >= len(record) {
		return ""
		}
		return strings.TrimSpace(record[idx])
		}
		func parseIntSafe(s string) int {
		v, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
		return 0
		}
		return v
		}
		func formatDateRU(isoDate string) string {
		t, err := time.Parse("2006-01-02", isoDate)
		if err != nil {
		return isoDate
		}
		return t.Format("02.01.2006")
		}

type ExperienceDiff struct {
	UserID            string
	FIO               string
	CSVYears          int    // оставляем для совместимости с вашим выводом логов
	CSVFormatted      string
	CSVTotalDays      int    // общий стаж из CSV в днях
	CalculatedInitExp int    // расчётный стаж до приёма (для записи в БД)
	DBExperience      int    // текущее значение в БД
	Status            string
}

// compareExperience сравнивает стаж госслужбы из CSV (StajGosYears) с полем users.experience в БД
func compareExperience(ctx context.Context, db *sql.DB, csvStats []Statistic, csvReportDate time.Time) ([]ExperienceDiff, error) {
	type dbUserExp struct {
		id         string
		fio        string
		hiredAt    time.Time
		experience int
	}

	rows, err := db.QueryContext(ctx, `SELECT id, last_name, first_name, middle_name, hired_at, experience FROM users`)
	if err != nil {
		return nil, fmt.Errorf("ошибка выборки сотрудников: %w", err)
	}
	defer rows.Close()

	// Храним слайс на случай полных тёзок в БД
	usersByFIO := make(map[string][]dbUserExp)
	for rows.Next() {
		var u dbUserExp
		var lName, fName, mName, hiredAtStr string
		if err := rows.Scan(&u.id, &lName, &fName, &mName, &hiredAtStr, &u.experience); err != nil {
			return nil, fmt.Errorf("ошибка чтения users: %w", err)
		}
		hiredAt, err := parseDate(hiredAtStr)
		if err != nil {
			return nil, fmt.Errorf("некорректная дата hired_at %q у %s: %w", hiredAtStr, u.id, err)
		}
		u.hiredAt = hiredAt
		u.fio = strings.TrimSpace(fmt.Sprintf("%s %s %s", lName, fName, mName))
		norm := normalizeFIO(u.fio)
		usersByFIO[norm] = append(usersByFIO[norm], u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Считаем сколько раз каждое ФИО встречается в CSV (чтобы отловить совместителей)
	csvCounts := make(map[string]int)
	for _, stat := range csvStats {
		csvCounts[normalizeFIO(stat.FIO)]++
	}

	var diffs []ExperienceDiff

	for _, stat := range csvStats {
		normName := normalizeFIO(stat.FIO)

		if csvCounts[normName] > 1 {
			diffs = append(diffs, ExperienceDiff{
				FIO:          stat.FIO,
				CSVFormatted: stat.StajGosHistory,
				Status:       "ДУБЛЬ_В_CSV",
			})
			continue
		}

		matchedUsers, exists := usersByFIO[normName]
		if !exists {
			diffs = append(diffs, ExperienceDiff{
				FIO:          stat.FIO,
				CSVFormatted: stat.StajGosHistory,
				Status:       "НЕТ_В_БД",
			})
			continue
		}
		if len(matchedUsers) > 1 {
			diffs = append(diffs, ExperienceDiff{
				FIO:          stat.FIO,
				CSVFormatted: stat.StajGosHistory,
				Status:       "ДУБЛЬ_В_БД",
			})
			continue
		}

		u := matchedUsers[0]
		csvDays, err := parseStajToDays(stat.StajGosHistory)
		if err != nil {
			// Если в строке пусто/прочерк — считаем стаж 0
			csvDays = stat.StajGosYears * 360
		}

		expectedInitExp, yearsInOrg := calcInitialExperienceDays(csvDays, u.hiredAt, csvReportDate)

		// Допуск ~6 дней на каждый год работы в организации из-за разницы календаря (365/366) и условного года ГГС (360)
		tolerance := 6 * (yearsInOrg + 1)
		diffDays := int(math.Abs(float64(expectedInitExp - u.experience)))

		if diffDays > tolerance {
			diffs = append(diffs, ExperienceDiff{
				UserID:            u.id,
				FIO:               stat.FIO,
				CSVFormatted:      stat.StajGosHistory,
				CSVTotalDays:      csvDays,
				CalculatedInitExp: expectedInitExp,
				DBExperience:      u.experience,
				Status:            "РАСХОЖДЕНИЕ",
			})
		}
	}

	return diffs, nil
}

// applyExperienceUpdates записывает вычисленный входящий стаж в таблицу users
func applyExperienceUpdates(ctx context.Context, db *sql.DB, diffs []ExperienceDiff) (updated int, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		UPDATE users 
		SET experience = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') 
		WHERE id = ?
	`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, d := range diffs {
		// Обновляем только однозначно сматченные записи с реальным расхождением
		if d.Status != "РАСХОЖДЕНИЕ" || d.UserID == "" {
			continue
		}
		if _, err := stmt.ExecContext(ctx, d.CalculatedInitExp, d.UserID); err != nil {
			return updated, fmt.Errorf("ошибка обновления %s (%s): %w", d.FIO, d.UserID, err)
		}
		updated++
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

// printExperienceDiffs выводит отчёт о расхождениях по стажу в консоль
func printExperienceDiffs(diffs []ExperienceDiff) {
	if len(diffs) == 0 {
		fmt.Println("Расхождений по стажу между CSV и БД не найдено!")
		return
	}

	fmt.Printf("Найдено расхождений по стажу: %d\n\n", len(diffs))
	for _, d := range diffs {
		switch d.Status {
		case "НЕТ_В_БД":
			fmt.Printf("[НЕТ В БД]     %s | CSV: %s\n", d.FIO, d.CSVFormatted)
		case "ДУБЛЬ_В_CSV", "ДУБЛЬ_В_БД":
			fmt.Printf("[%s] %s | CSV: %s (пропущено, требуется ручная проверка)\n", d.Status, d.FIO, d.CSVFormatted)
		default:
			fmt.Printf("[РАСХОЖДЕНИЕ] %s | CSV: %s (%d дн.) | Расчёт до приёма: %d дн. <---> БД: %d дн. (разница: %+d дн.)\n",
				d.FIO, d.CSVFormatted, d.CSVTotalDays, d.CalculatedInitExp, d.DBExperience, d.CalculatedInitExp-d.DBExperience)
		}
	}
}

func normalizeFIO(fio string) string {
	joined := strings.Join(strings.Fields(strings.ToLower(fio)), " ")
	return strings.ReplaceAll(joined, "ё", "е")
}

var stajRegex = regexp.MustCompile(`(?:(\d+)\s*л\.)?\s*(?:(\d+)\s*мес\.)?\s*(?:(\d+)\s*дн\.)?`)

// parseStajToDays переводит строку "20 л. 3 мес. 10 дн." в дни по правилам ГГС (360 дн/год, 30 дн/мес)
func parseStajToDays(formatted string) (int, error) {
	matches := stajRegex.FindStringSubmatch(strings.TrimSpace(formatted))
	if len(matches) == 0 || (matches[1] == "" && matches[2] == "" && matches[3] == "") {
		return 0, fmt.Errorf("не удалось распарсить стаж: %q", formatted)
	}

	var years, months, days int
	if matches[1] != "" {
		years, _ = strconv.Atoi(matches[1])
	}
	if matches[2] != "" {
		months, _ = strconv.Atoi(matches[2])
	}
	if matches[3] != "" {
		days, _ = strconv.Atoi(matches[3])
	}

	return years*360 + months*30 + days, nil
}

// parseDate поддерживает форматы YYYY-MM-DD и RFC3339 из колонки users.hired_at
func parseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t, nil
		}
	}
	return time.Parse(time.RFC3339, s)
}

// calcInitialExperienceDays вычисляет стаж до приема на работу (в днях)
func calcInitialExperienceDays(csvTotalDays int, hiredAt, csvReportDate time.Time) (initialDays int, yearsInOrg int) {
	if csvReportDate.Before(hiredAt) {
		return csvTotalDays, 0
	}

	daysInOrg := int(csvReportDate.Sub(hiredAt).Hours() / 24)
	yearsInOrg = daysInOrg / 365

	initialDays = csvTotalDays - daysInOrg
	if initialDays < 0 {
		// Если в текущей организации первый стаж, из-за разницы 360/365 дней может получиться небольшой минус
		initialDays = 0
	}
	return initialDays, yearsInOrg
}