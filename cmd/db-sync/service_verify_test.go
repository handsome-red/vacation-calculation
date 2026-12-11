package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"github.com/jmoiron/sqlx"

	"io"

		"github.com/handsome-red/vacation-calculation/internal/application/leavecalc"

	"github.com/handsome-red/vacation-calculation/internal/domain/user"

	"github.com/handsome-red/vacation-calculation/internal/domain/vacation"

	// Проверьте точный путь к вашему пакету sqlite-репозиториев:
	"github.com/handsome-red/vacation-calculation/internal/infrastructure/persistence/sqlite"


	_ "modernc.org/sqlite"
)

func TestVerifyBalancesWithService(t *testing.T) {
	dbPath := "../../data/vacations.db"
	csvPattern := "../../csv/*.csv"

	// 1. Загружаем эталонные данные из CSV (фильтр DATA_NP >= 2019-01-01)
	csvStats, err := countBalance(csvPattern)
	if err != nil {
		t.Fatalf("ошибка чтения CSV: %v", err)
	}

	csvByFIO := make(map[string]Statistic, len(csvStats))
	for _, s := range csvStats {
		csvByFIO[normalizeFIO(s.FIO)] = s
	}

	// 2. Открываем БД в режиме только для чтения и оборачиваем в sqlx.DB
	rawDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", dbPath))
	if err != nil {
		t.Fatalf("ошибка открытия БД: %v", err)
	}
	defer rawDB.Close()

	db := sqlx.NewDb(rawDB, "sqlite")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 3. Инициализируем репозитории и сервис расчёта отпусков
	userRepo := sqlite.NewUserRepository(db)
	vacRepo := sqlite.NewVacationRepository(db)
	shiftRepo := sqlite.NewShiftRepository(db)
	calRepo := sqlite.NewCalendarDayRepository(db)
	openingRepo := sqlite.NewOpeningUsageRepository(db)
	wyRepo := sqlite.NewWorkYearRepository(db)

	leaveSvc := leavecalc.NewService(
		userRepo,
		vacRepo,
		shiftRepo,
		calRepo,
		openingRepo,
		wyRepo,
		vacation.NewWorkYearCalculator(),
	)

	// 4. Получаем список активных сотрудников из БД
	rows, err := db.QueryContext(ctx, `
		SELECT id, last_name, first_name, middle_name 
		FROM users 
		WHERE status = 'active'
		ORDER BY last_name, first_name
	`)
	if err != nil {
		t.Fatalf("ошибка выборки users: %v", err)
	}
	defer rows.Close()

	today := vacation.DateOf(time.Now())
	cutoff := time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)

	var checkedCount, diffsCount int

	for rows.Next() {
		var rawID, lName, fName, mName string
		if err := rows.Scan(&rawID, &lName, &fName, &mName); err != nil {
			t.Fatalf("ошибка сканирования users: %v", err)
		}
		fio := strings.TrimSpace(fmt.Sprintf("%s %s %s", lName, fName, mName))

		uid, err := user.ParseUserID(rawID)
		if err != nil {
			t.Errorf("[%s] некорректный ID %q: %v", fio, rawID, err)
			continue
		}

		u, err := userRepo.FindByID(ctx, uid)
		if err != nil {
			t.Errorf("[%s] не найден через userRepo: %v", fio, err)
			continue
		}

		snap, err := leaveSvc.Load(ctx, u, today, "")
		if err != nil {
			t.Errorf("[%s] ошибка leaveSvc.Load: %v", fio, err)
			continue
		}

		balances, err := snap.Balances(today, false)
		if err != nil {
			t.Errorf("[%s] ошибка snap.Balances: %v", fio, err)
			continue
		}

		// Считаем остатки в сервисе ТОЛЬКО для рабочих периодов, начавшихся с 2019-01-01
		var svcBase, svcIrr, svcSen int
		for _, b := range balances {
			if b.Year.From.Before(cutoff) {
				continue
			}
			svcBase += b.Full[vacation.KindBase]
			svcIrr += b.Full[vacation.KindIrregular]
			svcSen += b.Full[vacation.KindSeniority]
		}
		svcTotal := svcBase + svcIrr + svcSen

		stat, ok := csvByFIO[normalizeFIO(fio)]
		if !ok {
			t.Logf("[НЕТ В CSV]     %s | Сервис (>=2019): %d дн. (баз:%d, нсд:%d, высл:%d)",
				fio, svcTotal, svcBase, svcIrr, svcSen)
			continue
		}

		var csvBase, csvIrr, csvSen int
		for _, b := range stat.Balances {
			csvBase += parseIntSafe(b.BaseEnd)
			csvIrr += parseIntSafe(b.IrregularEnd)
			csvSen += parseIntSafe(b.SeniorityEnd)
		}
		csvTotal := csvBase + csvIrr + csvSen

		checkedCount++
		if svcTotal != csvTotal || svcBase != csvBase || svcIrr != csvIrr || svcSen != csvSen {
			t.Logf("[РАСХОЖДЕНИЕ]  %s | Сервис: %d (%d/%d/%d) <---> CSV: %d (%d/%d/%d)",
				fio, svcTotal, svcBase, svcIrr, svcSen, csvTotal, csvBase, csvIrr, csvSen)
			diffsCount++
		}
	}

	if err := rows.Err(); err != nil {
		t.Fatalf("ошибка итерации по users: %v", err)
	}

	t.Logf("Проверено сотрудников: %d | Найдено расхождений: %d", checkedCount, diffsCount)
}

// TestZeroBalancesBefore2019 зануляет остатки за периоды до 2019-01-01 через таблицу vacation_opening_usage.
// Запускается только при передаче APPLY_ZERO_2019=1.
func TestZeroBalancesBefore2019(t *testing.T) {
	if os.Getenv("APPLY_ZERO_2019") != "1" {
		t.Skip("Пропущено: для зануления старых остатков в БД запустите с APPLY_ZERO_2019=1")
	}

	dbPath := "../../data/vacations.db"
	if err := copyBackupFile(dbPath, dbPath+".bak"); err != nil {
		t.Fatalf("не удалось создать резервную копию БД: %v", err)
	}

	rawDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=rw&_txlock=immediate", dbPath))
	if err != nil {
		t.Fatalf("ошибка открытия БД на запись: %v", err)
	}
	defer rawDB.Close()

	db := sqlx.NewDb(rawDB, "sqlite")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	userRepo := sqlite.NewUserRepository(db)
	leaveSvc := leavecalc.NewService(
		userRepo,
		sqlite.NewVacationRepository(db),
		sqlite.NewShiftRepository(db),
		sqlite.NewCalendarDayRepository(db),
		sqlite.NewOpeningUsageRepository(db),
		sqlite.NewWorkYearRepository(db),
		vacation.NewWorkYearCalculator(),
	)

	rows, err := db.QueryContext(ctx, `SELECT id FROM users`)
	if err != nil {
		t.Fatalf("ошибка чтения users: %v", err)
	}
	var userIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			userIDs = append(userIDs, id)
		}
	}
	rows.Close()

	today := vacation.DateOf(time.Now())
	cutoff := time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)
	var zeroedYears int

	for _, rawID := range userIDs {
		uid, err := user.ParseUserID(rawID)
		if err != nil {
			continue
		}
		u, err := userRepo.FindByID(ctx, uid)
		if err != nil {
			continue
		}

		snap, err := leaveSvc.Load(ctx, u, today, "")
		if err != nil {
			t.Errorf("ошибка Load для %s: %v", rawID, err)
			continue
		}

		balances, err := snap.Balances(today, false)
		if err != nil {
			t.Errorf("ошибка Balances для %s: %v", rawID, err)
			continue
		}

		for _, b := range balances {
			if !b.Year.From.Before(cutoff) {
				continue
			}

			remBase := b.Full[vacation.KindBase]
			remIrr := b.Full[vacation.KindIrregular]
			remSen := b.Full[vacation.KindSeniority]

			if remBase == 0 && remIrr == 0 && remSen == 0 {
				continue
			}

			wyStart := b.Year.From.Format("2006-01-02")
			_, err := db.ExecContext(ctx, `
				INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority)
				VALUES (?, ?, max(0, ?), max(0, ?), max(0, ?))
				ON CONFLICT(user_id, work_year_start) DO UPDATE SET
					base = max(0, vacation_opening_usage.base + excluded.base),
					irregular = max(0, vacation_opening_usage.irregular + excluded.irregular),
					seniority = max(0, vacation_opening_usage.seniority + excluded.seniority)
			`, rawID, wyStart, remBase, remIrr, remSen)
			if err != nil {
				t.Fatalf("ошибка зануления года %s для %s: %v", wyStart, rawID, err)
			}
			zeroedYears++
		}
	}

	t.Logf("Готово! Занулено рабочих периодов до 2019 года: %d (бэкап сохранён в %s.bak)", zeroedYears, dbPath)
}

func copyBackupFile(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer dst.Close()

	_, err = io.Copy(dst, src)
	return err
}