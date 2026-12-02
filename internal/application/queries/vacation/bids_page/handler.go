package bids_page

import (
	"context"
)

type Handler struct {

}

func NewHandler() *Handler {
	return &Handler{}
}
// TODO
func (h *Handler) Handle(ctx context.Context, q Query) (*Result, error) {
	return &Result{
		Bids: []Bids{
			{
				FirstName:     "Test",
				SecondName:    "Test",
				Patronymic:    "Test",
				Position:      "Director",
				VacationStart: "01.01.2023",
			},
			{
				FirstName:     "Ivan",
				SecondName:    "Ivan",
				Patronymic:    "Ivan",
				Position:      "Employee",
				VacationStart: "02.01.2023",
			},
		},
	}, nil
}