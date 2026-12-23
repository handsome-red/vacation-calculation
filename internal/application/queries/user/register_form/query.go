package register_form

type Query struct {
	// Districts — какие теротделы предлагать (права руководителя); nil — все.
	Districts []string
}

type PositionOption struct {
	Code  string
	Title string
}

type DepartmentOption struct {
	Code         string
	Title        string
	DistrictCode string
}

type DistrictOption struct {
	Code  string
	Title string
}

type Form struct {
	LastName        string
	FirstName       string
	MiddleName      string
	Email           string
	BirthDate       string
	Experience      int
	HiredAt         string
	WorkdayDuration int
	InMaternity     bool
	// MaternityDate — дата начала декрета (YYYY-MM-DD); заполняется при InMaternity.
	MaternityDate string
}

type Result struct {
	Positions   []PositionOption
	Districts   []DistrictOption
	Departments []DepartmentOption

	Errors []string
	Today  string
	Form   Form
}
