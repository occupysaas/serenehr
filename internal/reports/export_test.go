package reports

import "testing"

func TestHarmless(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Mei": "Mei", "": "", "a=1": "a=1", "2026-12-31": "2026-12-31", "'x": "'x",
		"=1+1": "'=1+1", "+1 555": "'+1 555", "-1": "'-1", "@SUM(A1)": "'@SUM(A1)", "\t=1": "'\t'=1", "\r=1": "'\r'=1", "\n=1": "'\n'=1", "\tx": "'\tx",
		"x;=1+1;y": "x;'=1+1;y", "x, \"=1": "x, \"'=1", "x\t@y": "x\t'@y", " =1": "' =1", "\"=1": "'\"=1", "a;b, c-d": "a;b, c-d", "x;=1;=2": "x;'=1;'=2",
		"＝1": "'＝1", "＋1": "'＋1", "－1": "'－1", "＠x": "'＠x",
	} {
		if got := Harmless(text); got != want {
			t.Errorf("%q became %q, want %q", text, got, want)
		}
	}
}
