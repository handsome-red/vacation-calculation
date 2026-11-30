package get_user_schedule

import "context"

type Handler struct {

}

func NewHandler() *Handler {
	return &Handler{}
}

// MOCK
func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error) {
	return &Result{
		Vacations: []Vacations{
			{
				Position:      "Старший специалист 1 разряда",
				FullName:      "Иванов Иван Иванович",
				Base:          14,
				BaseDate:      "01.06.2026",
				Irregular:     3,
				IrregularDate: "15.06.2026",
				Seniority:     0,
				SeniorityDate: "",
				WorkPeriod:    "01.03.2026 — 28.02.2027",
			},
			{
				Position:      "Старший специалист 1 разряда",
				FullName:      "Иванов Иван Иванович",
				Base:          14,
				BaseDate:      "10.09.2026",
				Irregular:     0,
				IrregularDate: "",
				Seniority:     5,
				SeniorityDate: "24.09.2026",
				WorkPeriod:    "01.03.2026 — 28.02.2027",
			},
		},
		Status: "waiting",
	}, nil
}
