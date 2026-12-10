package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/handsome-red/vacation-calculation/internal/application/queries/balance/get_balance"
	"github.com/handsome-red/vacation-calculation/internal/config"
	"github.com/handsome-red/vacation-calculation/internal/domain/user"
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/di"
	_ "modernc.org/sqlite"
)

type nopLogger struct{}

func (nopLogger) Debug(context.Context, string, ...any) {}
func (nopLogger) Info(context.Context, string, ...any)  {}
func (nopLogger) Warn(context.Context, string, ...any)  {}
func (nopLogger) Error(context.Context, string, ...any) {}

type csvTarget struct {
	np      time.Time
	sortKey string
	osn     int
	nsd     int
	vysl    int
}

func main() {
	ctx := context.Background()
	container, err := di.NewContainer(ctx, config.Config{DatabasePath: "./data/vacations.db"}, nopLogger{})
	if err != nil {
		log.Fatalf("container: %v", err)
	}
	defer container.DB.Close()

	fioToTargets := loadTargets("/mnt/share/lich_export.csv", "/mnt/share/otp_export.csv")

	var userIDs []string
	if err := container.DB.SelectContext(ctx, &userIDs, "SELECT id FROM users ORDER BY last_name, first_name"); err != nil {
		log.Fatalf("select users: %v", err)
	}

	updatedRows := 0

	for _, rawID := range userIDs {
		uid, err := user.ParseUserID(rawID)
		if err != nil {
			continue
		}
		u, err := container.UserRepo.FindByID(ctx, uid)
		if err != nil {
			continue
		}
		fio := normFIO(u.LastName(), u.FirstName(), u.MiddleName())
		targets, ok := fioToTargets[fio]
		if !ok || len(targets) == 0 {
			continue
		}

		// Получаем текущий расчёт баланса ровно так же, как его видит страница в браузере
		balRes, err := container.GetBalanceUseCase.Handle(ctx, get_balance.Query{UserID: u.ID().String()})
		if err != nil {
			continue
		}

		usedIdx := make(map[int]bool)
		for _, tgt := range targets {
			bestIdx := -1
			bestDiff := 261
			for i, row := range balRes.Balances {
				if usedIdx[i] {
					continue
				}
				rowStart, err := time.Parse("02.01.2006", row.YearStart)
				if err != nil {
					rowStart, _ = time.Parse("2006-01-02", row.YearStart)
				}
				if rowStart.IsZero() {
					continue
				}
				diff := absDays(rowStart, tgt.np)
				if diff < bestDiff {
					bestDiff = diff
					bestIdx = i
				}
			}
			if bestIdx == -1 {
				continue
			}
			usedIdx[bestIdx] = true

			got := balRes.Balances[bestIdx]
			rowStart, err := time.Parse("02.01.2006", got.YearStart)
			if err != nil {
				rowStart, _ = time.Parse("2006-01-02", got.YearStart)
			}
			wyStartISO := rowStart.Format("2006-01-02")

			if got.Base == tgt.osn && got.Irregular == tgt.nsd && got.Seniority == tgt.vysl {
				continue
			}

			// Читаем текущее значение opening_usage для этого рабочего года
			var curB, curI, curS int
			_ = container.DB.QueryRowContext(ctx,
				"SELECT base, irregular, seniority FROM vacation_opening_usage WHERE user_id = ? AND work_year_start = ?",
				u.ID().String(), wyStartISO,
			).Scan(&curB, &curI, &curS)

			// Прибавляем разницу (сколько лишних дней сейчас висит в БД по сравнению с CSV)
			newB := maxZero(curB + (got.Base - tgt.osn))
			newI := maxZero(curI + (got.Irregular - tgt.nsd))
			newS := maxZero(curS + (got.Seniority - tgt.vysl))

			if newB == 0 && newI == 0 && newS == 0 {
				_, _ = container.DB.ExecContext(ctx,
					"DELETE FROM vacation_opening_usage WHERE user_id = ? AND work_year_start = ?",
					u.ID().String(), wyStartISO,
				)
			} else {
				_, _ = container.DB.ExecContext(ctx,
					`INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority)
					 VALUES (?, ?, ?, ?, ?)
					 ON CONFLICT(user_id, work_year_start) DO UPDATE SET
					   base = excluded.base, irregular = excluded.irregular, seniority = excluded.seniority`,
					u.ID().String(), wyStartISO, newB, newI, newS,
				)
			}
			updatedRows++
		}
	}

	fmt.Printf("Готово! Синхронизировано рабочих периодов (включая 2026-2027): %d\n", updatedRows)
}

func loadTargets(lichPath, otpPath string) map[string][]csvTarget {
	emps := readCSV(lichPath)
	otps := readCSV(otpPath)

	vnutToFIO := make(map[string]string)
	for _, e := range emps {
		if v := strings.TrimSpace(e["VNUT_N"]); v != "" {
			vnutToFIO[v] = normFIO(e["FAM"], e["IM"], e["OTCH"])
		}
	}

	byVnut := make(map[string]map[string]csvTarget)
	for _, o := range otps {
		if strings.EqualFold(strings.TrimSpace(o["ISKL"]), "T") {
			continue
		}
		v := strings.TrimSpace(o["VNUT_N"])
		npStr := normDateStr(o["DATA_NP"])
		if v == "" || npStr == "" {
			continue
		}
		npTime, err := time.Parse("2006-01-02", npStr)
		if err != nil {
			continue
		}
		vs := parseInt(o["DN_VS"])
		vsDolj := parseInt(o["DN_VSDOLJ"])
		vsDop := parseInt(o["DN_VSDOP"])
		hasUsage := "0"
		if vs > 0 || vsDolj > 0 || vsDop > 0 {
			hasUsage = "1"
		}
		sortKey := hasUsage + "|" + normDateStr(o["DATA_N"]) + "|" + strings.TrimSpace(o["VCOD"])

		if byVnut[v] == nil {
			byVnut[v] = make(map[string]csvTarget)
		}
		if prev, exists := byVnut[v][npStr]; !exists || sortKey >= prev.sortKey {
			byVnut[v][npStr] = csvTarget{
				np:      npTime,
				sortKey: sortKey,
				osn:     maxZero(parseInt(o["DN_OSN"]) - vs),
				nsd:     maxZero(parseInt(o["DN_DOLJ"]) - vsDolj),
				vysl:    maxZero(parseInt(o["DN_DOP"]) - vsDop),
			}
		}
	}

	res := make(map[string][]csvTarget)
	for v, periods := range byVnut {
		fio := vnutToFIO[v]
		if fio == "" {
			continue
		}
		for _, p := range periods {
			res[fio] = append(res[fio], p)
		}
	}
	return res
}

func readCSV(path string) []map[string]string {
	raw, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("read %s: %v", path, err)
	}
	raw = bytes.ReplaceAll(raw, []byte{0}, []byte{})
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(raw))
	r.Comma = ';'
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	headers, _ := r.Read()
	for i := range headers {
		headers[i] = strings.TrimSpace(strings.TrimPrefix(headers[i], "\ufeff"))
	}
	var out []map[string]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		row := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(rec) {
				row[h] = strings.TrimSpace(rec[i])
			}
		}
		out = append(out, row)
	}
	return out
}

func normFIO(l, f, m string) string {
	c := func(s string) string {
		return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "ё", "е")
	}
	return strings.TrimSpace(c(l) + " " + c(f) + " " + c(m))
}

func normDateStr(s string) string {
	s = strings.TrimSpace(s)
	if _, err := time.Parse("2006-01-02", s); err == nil {
		return s
	}
	if d, err := time.Parse("02.01.2006", s); err == nil {
		return d.Format("2006-01-02")
	}
	return ""
}

func parseInt(s string) int {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if s == "" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int(f)
}

func maxZero(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

func absDays(a, b time.Time) int {
	d := int(a.Sub(b).Hours() / 24)
	if d < 0 {
		return -d
	}
	return d
}
