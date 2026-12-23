package leavecalc_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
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

type csvPeriodTarget struct {
	np      time.Time
	sortKey string
	osn     int
	nsd     int
	vysl    int
}

func TestMigrationBalances(t *testing.T) {
	dbPath := "../../../data/vacations.db"
	lichPath := "/mnt/share/lich_export.csv"
	otpPath := "/mnt/share/otp_export.csv"

	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		t.Skip("data/vacations.db не найден")
	}
	for _, p := range []string{lichPath, otpPath} {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			t.Skipf("нет файла выгрузки %s", p)
		}
	}

	ctx := context.Background()
	container, err := di.NewContainer(ctx, config.Config{DatabasePath: dbPath}, nopLogger{})
	if err != nil {
		t.Fatalf("new container: %v", err)
	}
	defer container.DB.Close()

	fioToTargets := loadExpectedCSVTargets(t, lichPath, otpPath)

	var userIDs []string
	if err := container.DB.SelectContext(ctx, &userIDs, "SELECT id FROM users ORDER BY last_name, first_name"); err != nil {
		t.Fatalf("select users: %v", err)
	}

	checkedYears := 0
	mismatches := 0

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

		// Вызываем ровно тот же UseCase, который строит страницу "Баланс отпусков" в браузере
		balRes, err := container.GetBalanceUseCase.Handle(ctx, get_balance.Query{UserID: u.ID().String()})
		if err != nil {
			t.Errorf("Пользователь %s: ошибка GetBalance: %v", fio, err)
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
			checkedYears++

			got := balRes.Balances[bestIdx]
			if got.Base != tgt.osn || got.Irregular != tgt.nsd || got.Seniority != tgt.vysl {
				mismatches++
				if mismatches <= 30 {
					t.Errorf("РАСХОЖДЕНИЕ | %s | Год БД %s..%s: получено [%d/%d/%d], ожидалось по CSV [%d/%d/%d]",
						fio, got.YearStart, got.YearEnd,
						got.Base, got.Irregular, got.Seniority,
						tgt.osn, tgt.nsd, tgt.vysl,
					)
				}
			}
		}
	}

	t.Logf("ИТОГО ПРОВЕРЕНО ГОДОВ: %d | СОВПАЛО: %d | РАСХОЖДЕНИЙ: %d",
		checkedYears, checkedYears-mismatches, mismatches)
}

func loadExpectedCSVTargets(t *testing.T, lichPath, otpPath string) map[string][]csvPeriodTarget {
	t.Helper()
	emps := readSemicolonCSV(t, lichPath)
	otps := readSemicolonCSV(t, otpPath)

	vnutToFIO := make(map[string]string)
	for _, e := range emps {
		v := strings.TrimSpace(e["VNUT_N"])
		if v != "" {
			vnutToFIO[v] = normFIO(e["FAM"], e["IM"], e["OTCH"])
		}
	}

	byVnut := make(map[string]map[string]csvPeriodTarget)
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

		vs := parseCSVInt(o["DN_VS"])
		vsDolj := parseCSVInt(o["DN_VSDOLJ"])
		vsDop := parseCSVInt(o["DN_VSDOP"])
		hasUsage := "0"
		if vs > 0 || vsDolj > 0 || vsDop > 0 {
			hasUsage = "1"
		}
		dnStr := normDateStr(o["DATA_N"])
		vcod := strings.TrimSpace(o["VCOD"])
		sortKey := hasUsage + "|" + dnStr + "|" + vcod

		remOsn := maxZero(parseCSVInt(o["DN_OSN"]) - vs)
		remNsd := maxZero(parseCSVInt(o["DN_DOLJ"]) - vsDolj)
		remVysl := maxZero(parseCSVInt(o["DN_DOP"]) - vsDop)

		if byVnut[v] == nil {
			byVnut[v] = make(map[string]csvPeriodTarget)
		}
		if prev, exists := byVnut[v][npStr]; !exists || sortKey >= prev.sortKey {
			byVnut[v][npStr] = csvPeriodTarget{
				np:      npTime,
				sortKey: sortKey,
				osn:     remOsn,
				nsd:     remNsd,
				vysl:    remVysl,
			}
		}
	}

	res := make(map[string][]csvPeriodTarget)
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

func readSemicolonCSV(t *testing.T, path string) []map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	raw = bytes.ReplaceAll(raw, []byte{0}, []byte{})
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

	r := csv.NewReader(bytes.NewReader(raw))
	r.Comma = ';'
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	headers, err := r.Read()
	if err != nil {
		t.Fatalf("read headers %s: %v", path, err)
	}
	for i := range headers {
		headers[i] = strings.TrimSpace(strings.TrimPrefix(headers[i], "\ufeff"))
	}

	var out []map[string]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read row %s: %v", path, err)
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

func parseCSVInt(s string) int {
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
