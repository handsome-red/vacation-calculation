package create_vacations

import (
	"encoding/json"
	"testing"
)

func TestCommand_UnmarshalJSON(t *testing.T) {
	tests := []struct{
		name string
		rawJSON	string
		wantLen int
	} {
		{
			name: "single_period",
			rawJSON:
			`{
				"userId": "5ae92ed3-bb85-42d4-972c-124910ac86b4",
				"periods": [
					{"kind": "auto", "startDate": "2026-12-01", "endDate": "2026-12-10"}
				]
			}`,
			wantLen: 1,
		},
		{
			name: "two_periods",
			rawJSON:
			`{
				"userId": "5ae92ed3-bb85-42d4-972c-124910ac86b4",
				"periods": [
					{"kind": "auto", "startDate": "2026-12-01", "endDate": "2026-12-10"},
					{"kind": "auto", "startDate": "2026-12-01", "endDate": "2026-12-10"}
				]
			}`,
			wantLen: 2,
		},
	}


	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cmd Command
			if err := json.Unmarshal([]byte(tt.rawJSON), &cmd); err != nil {
				t.Fatalf("ошибка парсинга JSON: %v", err)
			}
		
			if len(cmd.Periods) != tt.wantLen {
				t.Fatalf("ожидался 1 период, получено %d", len(cmd.Periods))
			}

			for i, p := range cmd.Periods {
				if p.Start.IsZero() || p.End.IsZero() {
					t.Fatalf("период [%d]: даты не распарсились (остались нулевыми): %+v", i, p)
				}
			}
		})
	}

}