package imports

import "testing"

func TestDates(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		values []string
		order  string
		sure   bool
	}{
		{nil, "ymd", true},
		{[]string{"2026-12-31", "", "2026-01-02"}, "ymd", true},
		{[]string{"03/04/2026", "31/12/2026"}, "dmy", true},
		{[]string{"12/31/2026", "03/04/2026"}, "mdy", true},
		{[]string{"31.12.2026"}, "dmy", true},
		{[]string{"2026-12-31", "12/31/2026"}, "mdy", true},
		{[]string{"04/04/2026"}, "dmy", true},
		{[]string{"03/04/2026"}, "dmy", false},
		{[]string{"03/04/2026", "soon", "31/31/2026"}, "dmy", false},
		{[]string{"31/12/2026", "12/31/2026"}, "", false},
	} {
		if order, sure := dateOrder(c.values); order != c.order || sure != c.sure {
			t.Errorf("%q: %q %v, want %q %v", c.values, order, sure, c.order, c.sure)
		}
	}
	for _, c := range []struct{ text, order, want string }{
		{"2026-12-31", "ymd", "2026-12-31"}, {"2026-12-31", "mdy", "2026-12-31"}, {"2026/1/2", "ymd", "2026-01-02"},
		{"31/12/2026", "dmy", "2026-12-31"}, {"12/31/2026", "mdy", "2026-12-31"}, {"31.12.2026", "dmy", "2026-12-31"}, {"3-4-2026", "mdy", "2026-03-04"},
		{"30/02/2026", "dmy", ""}, {"12/31/2026", "dmy", ""}, {"31/12/2026", "ymd", ""}, {"31/12.2026", "dmy", ""}, {"31/12/26", "dmy", ""}, {"soon", "dmy", ""}, {"", "dmy", ""}, {"01/01/1500", "dmy", ""},
	} {
		if got, ok := readDate(c.text, c.order); got != c.want || ok != (c.want != "") {
			t.Errorf("%q as %s: %q %v, want %q", c.text, c.order, got, ok, c.want)
		}
	}
}

func TestAmounts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		values []string
		mark   string
		sure   bool
	}{
		{[]string{"", "52000", "USD 41000"}, ".", true},
		{[]string{"52,000.00"}, ".", true},
		{[]string{"52.000,00"}, ",", true},
		{[]string{"52 000,00 €", "52.000"}, ",", true},
		{[]string{"1,234,567"}, ".", true},
		{[]string{"52000.00 USD"}, ".", true},
		{[]string{"0.500"}, ".", true},
		{[]string{"52000,125"}, ",", true},
		{[]string{"52.000", "41.500"}, ".", false},
		{[]string{"$52,000"}, ".", false},
		{[]string{"52,000.00", "52.000,00"}, "", false},
	} {
		if mark, sure := decimalMark(c.values); mark != c.mark || sure != c.sure {
			t.Errorf("%q: %q %v, want %q %v", c.values, mark, sure, c.mark, c.sure)
		}
	}
	for _, c := range []struct{ text, mark, company, want string }{
		{"52000", ".", "USD", "52000.00 USD"}, {"52,000.00", ".", "EUR", "52000.00 EUR"}, {"52.000,00", ",", "EUR", "52000.00 EUR"},
		{"52 000,00 €", ",", "USD", "52000.00 EUR"}, {"52\u202f000,5\u00a0€", ",", "USD", "52000.50 EUR"}, {"£1'000", ".", "USD", "1000.00 GBP"},
		{"$52,000", ".", "USD", "52000.00 USD"}, {"$52,000", ".", "CAD", "52000.00 CAD"}, {"$52,000 AUD", ".", "USD", "52000.00 AUD"},
		{"USD 52000", ".", "EUR", "52000.00 USD"}, {"52000.00 usd", ".", "EUR", "52000.00 USD"}, {"52.000", ",", "USD", "52000.00 USD"}, {"52.000", ".", "USD", "52.000 USD"},
		{"$52,000", ".", "EUR", ""}, {"$5 EUR", ".", "USD", ""}, {"52,000.00", ",", "USD", ""}, {"5,20,00", ".", "USD", ""}, {"52,00", ".", "USD", ""},
		{"-5", ".", "USD", ""}, {"USD", ".", "USD", ""}, {"USD 5 EUR", ".", "USD", ""}, {"", ".", "USD", ""}, {"a lot", ".", "USD", ""},
	} {
		if got, ok := readAmount(c.text, c.mark, c.company); got != c.want || ok != (c.want != "") {
			t.Errorf("%q with %q: %q %v, want %q", c.text, c.mark, got, ok, c.want)
		}
	}
}
