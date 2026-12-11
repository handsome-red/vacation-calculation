package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite" // проверьте ваш импорт драйвера sqlite
)

const cutoffDate = "2019-01-01"

func main() {
	zeroOld := flag.Bool("zero-before-2019", false, "Занулить остатки по рабочим годам до 2019-01-01 в БД")
	dbPath := flag.String("db", "data/vacations.db", "Путь к файлу SQLite")
	csvPattern := flag.String("csv", "./csv/*.csv", "Паттерн пути к CSV файлам")
	flag.Parse()

	mode := "ro"
	if *zeroOld {
		mode = "rw"
	}

	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=%s&_txlock=immediate", *dbPath, mode))
	if err != nil {
		fmt.Println("Ошибка открытия БД:", err)
		os.Exit(1)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Опциональное зануление остатков до 2019 года
	if *zeroOld {
		if err := zeroBalancesBefore2019(ctx, db); err != nil {
			fmt.Println("Ошибка зануления старых остатков:", err)
			os.Exit(1)
		}
		fmt.Println("Остатки за периоды до 2019-01-01 успешно занулены.")
	}

	// 2. Читаем эталонные остатки из CSV (используйте вашу функцию из cmd/db-sync)
	// csvStats, err := countBalance(*csvPattern)
	_ = csvPattern

	// 3. Инициализируем ваш сервис расчёта отпусков
	// repo := repository.New(db)
	// vacationSvc := service.NewVacationService(repo)

	// 4. Проходим по активным сотрудникам и сверяем остатки через сервис
	rows, err := db.QueryContext(ctx, `
		SELECT id, last_name, first_name, middle_name 
		FROM users 
		WHERE status = 'active'
		ORDER BY last_name, first_name
	`)
	if err != nil {
		fmt.Println("Ошибка чтения users:", err)
		os.Exit(1)
	}
	defer rows.Close()

	asOfDate := time.Now()
	_ = asOfDate

	for rows.Next() {
		var userID, lName, fName, mName string
		if err := rows.Scan(&userID, &lName, &fName, &mName); err != nil {
			fmt.Println("Ошибка сканирования:", err)
			continue
		}
		fio := strings.TrimSpace(fmt.Sprintf("%s %s %s", lName, fName, mName))

		// Вызываем метод вашего сервиса:
		// balance, err := vacationSvc.CalculateUserBalance(ctx, userID, asOfDate)
		// if err != nil {
		//     fmt.Printf("[ОШИБКА СЕРВИСА] %s: %v\n", fio, err)
		//     continue
		// }

		// Считаем сумму остатков только начиная с 2019 года:
		var totalServiceRemaining int
		// for _, wy := range balance.WorkYears {
		//     if wy.EndDate < cutoffDate { // или wy.StartDate < cutoffDate
		//         continue
		//     }
		//     totalServiceRemaining += wy.Remaining
		// }

		// Сравниваем totalServiceRemaining с значением из CSV для этого ФИО
		_ = fio
		_ = totalServiceRemaining
	}
}

// zeroBalancesBefore2019 закрывает остатки за рабочие годы до 2019-01-01
// через заполнение vacation_opening_usage (чтобы не удалять исторические записи)
func zeroBalancesBefore2019(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Вставляем или обновляем начальное использование (opening_usage) для всех рабочих лет до 2019 года,
	// выставляя использованные дни равными стандартным лимитам (например, 28 или 30 для ГГС).
	// Точные лимиты лучше подставить из логики вашего сервиса.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority)
		SELECT wy.user_id, wy.start_date, 30, 3, 10
		FROM work_years wy
		WHERE wy.end_date < ?
		ON CONFLICT(user_id, work_year_start) DO UPDATE SET
			base = excluded.base,
			irregular = excluded.irregular,
			seniority = excluded.seniority
	`, cutoffDate)
	if err != nil {
		return fmt.Errorf("ошибка обновления vacation_opening_usage: %w", err)
	}

	return tx.Commit()
}
