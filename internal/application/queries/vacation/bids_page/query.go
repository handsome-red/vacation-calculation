package bids_page

type Query struct {
	Now string
}

// TODO
type Bids struct {
	FirstName  string `json:"first_name"`
	SecondName string `json:"second_name"`
	Patronymic string `json:"patronymic"`

	Position string `json:"position"`

	VacationStart string `json:"vacation_start"`
}


type Result struct {
	Bids []Bids `json:"bids"`
}