package main

import (
	"testing"
)

func TestCountBalance_RealCSV_2026_12_10(t *testing.T) {
	stats, err := countBalance("../../csv/*.csv")
	if err != nil {
		t.Fatalf("ошибка парсинга CSV: %v", err)
	}

	byFIO := make(map[string]Statistic, len(stats))
	for _, s := range stats {
		byFIO[s.FIO] = s
	}

	tests := []struct {
		name           string
		fio            string
		wantGosYears   int
		wantGosHistory string
		workYearStart  string
		workYearEnd    string
		wantBaseStart  string
		wantIrrStart   string
		wantSenStart   string
		wantBaseEnd    string
		wantIrrEnd     string
		wantSenEnd     string
	}{
		{
			name:           "Авдонина Любовь Геннадьевна",
			fio:            "Авдонина Любовь Геннадьевна",
			wantGosYears:   21,
			wantGosHistory: "21 л. 9 мес. 10 дн.",
			workYearStart:  "01.03.2019",
			workYearEnd:    "29.02.2020",
			wantBaseStart:  "30",
			wantIrrStart:   "3",
			wantSenStart:   "10",
			wantBaseEnd:    "0",
			wantIrrEnd:     "2",
			wantSenEnd:     "10",
		},
		{
			name:           "Абзалова Ираида Николаевна",
			fio:            "Абзалова Ираида Николаевна",
			wantGosYears:   18,
			wantGosHistory: "18 л. 6 мес. 27 дн.",
			workYearStart:  "10.01.2024",
			workYearEnd:    "09.01.2025",
			wantBaseStart:  "30",
			wantIrrStart:   "0",
			wantSenStart:   "10",
			wantBaseEnd:    "0",
			wantIrrEnd:     "0",
			wantSenEnd:     "0",
		},
		{
			name:           "Гайфутдинова Флюза Загитовна",
			fio:            "Гайфутдинова Флюза Загитовна",
			wantGosYears:   17,
			wantGosHistory: "17 л. 10 мес. 28 дн.",
			workYearStart:  "11.01.2019",
			workYearEnd:    "04.10.2022",
			wantBaseStart:  "30",
			wantIrrStart:   "3",
			wantSenStart:   "10",
			wantBaseEnd:    "0",
			wantIrrEnd:     "0",
			wantSenEnd:     "0",
		},
		// {
		// 	name:           "Ахметзянова Динара Рафхатовна",
		// 	fio:            "Ахметзянова Динара Рафхатовна",
		// 	wantGosYears:   8,
		// 	wantGosHistory: "8 л. 2 мес. 6 дн.",
		// 	workYearStart:  "01.10.2019",
		// 	workYearEnd:    "30.09.2020",
		// 	wantBaseStart:  "30",
		// 	wantIrrStart:   "3",
		// 	wantSenStart:   "1",
		// 	wantBaseEnd:    "0",
		// 	wantIrrEnd:     "0",
		// 	wantSenEnd:     "0",
		// },
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			emp, ok := byFIO[tc.fio]
			if !ok {
				t.Fatalf("сотрудник %q не найден в результатах", tc.fio)
			}

			if emp.StajGosYears != tc.wantGosYears {
				t.Errorf("полных лет стажа ГГС: получено %d (%s), ожидалось %d",
					emp.StajGosYears, emp.StajGosHistory, tc.wantGosYears)
			}

			if emp.StajGosHistory != tc.wantGosHistory {
				t.Errorf("точный стаж ГГС: получено %q, ожидалось %q",
					emp.StajGosHistory, tc.wantGosHistory)
			}

			var targetBalance *Balance
			for i := range emp.Balances {
				if emp.Balances[i].WorkYearStart == tc.workYearStart && emp.Balances[i].WorkYearEnd == tc.workYearEnd {
					targetBalance = &emp.Balances[i]
					break
				}
			}
			if targetBalance == nil {
				t.Fatalf("рабочий период %s - %s не найден", tc.workYearStart, tc.workYearEnd)
			}

			gotStart := targetBalance.BaseStart + "/" + targetBalance.IrregularStart + "/" + targetBalance.SeniorityStart
			wantStart := tc.wantBaseStart + "/" + tc.wantIrrStart + "/" + tc.wantSenStart
			if gotStart != wantStart {
				t.Errorf("остатки на начало %s: получено %s, ожидалось %s",
					tc.workYearStart, gotStart, wantStart)
			}

			gotEnd := targetBalance.BaseEnd + "/" + targetBalance.IrregularEnd + "/" + targetBalance.SeniorityEnd
			wantEnd := tc.wantBaseEnd + "/" + tc.wantIrrEnd + "/" + tc.wantSenEnd
			if gotEnd != wantEnd {
				t.Errorf("остатки на конец %s: получено %s, ожидалось %s",
					tc.workYearEnd, gotEnd, wantEnd)
			}
		})
	}
}
