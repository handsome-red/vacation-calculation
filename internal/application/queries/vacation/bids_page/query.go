package bids_page

type Query struct {
	From string
	Now  string
}

type Bids struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`

	FirstName  string `json:"first_name"`
	SecondName string `json:"second_name"`
	Patronymic string `json:"patronymic"`

	Position string `json:"position"`

	VacationStart string `json:"vacation_start"`

	DaysLeft int `json:"left"`
}

type Result struct {
	Bids []Bids `json:"bids"`
}
