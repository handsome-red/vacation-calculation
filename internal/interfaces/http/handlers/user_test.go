package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSplitRemaining(t *testing.T) {
	cases := []struct {
		in            float64
		rest, planned float64
	}{
		{-35.8333, 0, 35.8333}, // оформлено авансом
		{0, 0, 0},
		{7.1667, 7.1667, 0}, // earning идёт, аванса нет
	}
	for _, c := range cases {
		rest, planned := splitRemaining(c.in)
		if rest != c.rest || planned != c.planned {
			t.Errorf("splitRemaining(%v) = (%v, %v), want (%v, %v)",
				c.in, rest, planned, c.rest, c.planned)
		}
	}
}

func TestUserCardRendersPlannedRow(t *testing.T) {
	tpls, err := NewTemplates()
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}

	newData := func() *userPageData {
		return &userPageData{
			LastName: "Тестова",
			Current: currentYearView{
				Range:     "16.10.2026 – 15.10.2027",
				Total:     43,
				Earned:    7.2,
				Used:      43,
				Available: 0,
				Remaining: 0,
				Planned:   35.8,
				Today:     "23.12.2026",
			},
		}
	}

	w := httptest.NewRecorder()
	if err := tpls.Render(w, "user.html", newData()); err != nil {
		t.Fatalf("render: %v", err)
	}
	body := w.Body.String()
	for _, want := range []string{"Остаток", "Запланировано", "35.8 дн.", "0.0 дн."} {
		if !strings.Contains(body, want) {
			t.Errorf("card с авансом: в HTML нет %q", want)
		}
	}

	// Без аванса строка «Запланировано» не выводится.
	data := newData()
	data.Current.Planned = 0
	data.Current.Remaining = 7.2
	w = httptest.NewRecorder()
	if err := tpls.Render(w, "user.html", data); err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(w.Body.String(), "Запланировано") {
		t.Error("card без аванса: строка «Запланировано» не должна выводиться")
	}
}
