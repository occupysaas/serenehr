package jobs

import (
	"reflect"
	"strings"
	"testing"
)

func TestPlain(t *testing.T) {
	t.Parallel()
	for from, want := range map[string]string{
		"":                                      "",
		"Two\n\nparagraphs & a < b":             "Two\n\nparagraphs & a < b",
		"Knows List<String> and &amp;":          "Knows List<String> and &amp;",
		"<p>One</p><p>Two&nbsp;&amp; three</p>": "One\n\nTwo & three",
		"<p>One\n  line</p>":                    "One line",
		"A<br>B<br/>C":                          "A\nB\nC",
		"<h2>You</h2><ul><li>ride</li><li><p>repair</p></li></ul><p>End</p>":  "You\n\n- ride\n- repair\n\nEnd",
		"<ul><li>a<ul><li>b</li></ul></li><li>c</li></ul>":                    "- a\n- b\n- c",
		"<p>Hi<script>alert('<p>x</p>')</script> there<style>p{}</style></p>": "Hi there",
		"<b>unclosed <i>tags":          "unclosed tags",
		"<p>x</p><script>never closed": "x",
		`<img src=x onerror="alert(1)"><a href="javascript:alert(1)">Apply</a>`: "Apply",
		"<p>&lt;script&gt;</p>":                        "<script>",
		"<!-- secret --><p>x</p>":                      "x",
		"<table><tr><td>a</td><td>b</td></tr></table>": "a b",
		"<p>שלום</p>":                                  "שלום",
		// Words in angle brackets aren't HTML.
		"Contact <name> at once\n\nThen\n- a": "Contact <name> at once\n\nThen\n- a",
		"Use the <title> field\n\nAfter":      "Use the <title> field\n\nAfter",
		// Only scripts and styles hide the rest if they never end.
		"<p>a</p><svg>never closed<p>kept</p>":             "a\n\nnever closed\n\nkept",
		"<p>a</p><iframe>never closed<p>kept</p>":          "a\n\nnever closed\n\nkept",
		"<p>a</p><SVG><text>no</text></SVG><p>b</p>":       "a\n\nb",
		"<html><title>no</title><body>yes</body></html>":   "yes",
		"<dl><dt>Pay</dt><dd>5</dd></dl>":                  "Pay\n5",
		"<main>One</main><header>Two</header><pre>3</pre>": "One\nTwo\n\n3",
	} {
		if got := plain(from); got != want {
			t.Errorf("plain(%q) = %q, want %q", from, got, want)
		}
	}
	if got := plain(strings.Repeat("<div>", 10000) + "x"); got != "x" {
		t.Errorf("many tags = %q", got)
	}
}

// Each tag that never ends must not read the rest again.
func TestPlainManyUnclosed(t *testing.T) {
	t.Parallel()
	if got := plain(strings.Repeat("<svg>", 200000) + "x"); got != "x" {
		t.Errorf("many unclosed tags give %d characters", len(got))
	}
}

func TestBlocks(t *testing.T) {
	t.Parallel()
	got := blocks("You\nride\r\n\r\n- a\n* b\n• c\nEnd\n\n\n-no list\n- \n")
	want := []block{{Text: "You\nride"}, {List: []string{"a", "b", "c"}}, {Text: "End"}, {Text: "-no list"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks = %#v", got)
	}
}
