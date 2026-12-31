package jobs

import (
	"maps"
	"slices"
	"testing"
)

func TestTexts(t *testing.T) {
	t.Parallel()
	want := slices.Sorted(maps.Keys(texts["en"]))
	for _, language := range []string{"en", "de", "fr", "pt-BR", "he"} {
		if got := slices.Sorted(maps.Keys(texts[language])); !slices.Equal(got, want) {
			t.Errorf("%s has %v, want %v", language, got, want)
		}
		for name, text := range texts[language] {
			if text == "" {
				t.Errorf("%s has no %s", language, name)
			}
		}
	}
}
