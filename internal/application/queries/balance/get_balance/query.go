package get_balance

type Query struct {
	UserID string
}

type YearBalance struct {
	YearStart string `json:"year_start"`
	YearEnd   string `json:"year_end"`

	Base      int `json:"base"`
	Irregular int `json:"irregular"`
	Seniority int `json:"seniority"`
}

type Result struct {
	Balances []YearBalance `json:"balances"`
}