package jobs

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// plain turns HTML into text with paragraphs and lists. A text without HTML stays as it is.
func plain(source string) string {
	var out strings.Builder
	var seen bool      // any HTML
	var skip atom.Atom // the element whose content nobody should read
	var lists int
	gap := "" // what comes before the next word: nothing, a space or new lines
	apart := func(by string) {
		if lists > 0 && by == "\n\n" {
			by = "\n"
		}
		if len(by) > len(gap) || gap == " " && by != "" {
			gap = by
		}
	}
	write := func(text string) {
		if out.Len() > 0 {
			out.WriteString(gap)
		}
		gap = ""
		out.WriteString(text)
	}
	for z := html.NewTokenizer(strings.NewReader(source)); ; {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		token := z.Token()
		switch kind {
		case html.CommentToken, html.DoctypeToken:
			seen = true
		case html.TextToken:
			if skip != 0 {
				continue
			}
			words := strings.Fields(token.Data)
			if len(words) == 0 {
				if token.Data != "" {
					apart(" ")
				}
				continue
			}
			if strings.TrimLeft(token.Data, " \t\r\n\f\u00a0") != token.Data {
				apart(" ")
			}
			write(strings.Join(words, " "))
			if strings.TrimRight(token.Data, " \t\r\n\f\u00a0") != token.Data {
				apart(" ")
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			start := kind != html.EndTagToken
			if token.DataAtom != 0 {
				seen = true
			}
			if skip != 0 {
				if !start && token.DataAtom == skip {
					skip = 0
				}
				continue
			}
			switch token.DataAtom {
			case atom.Script, atom.Style, atom.Title, atom.Template, atom.Iframe, atom.Noscript, atom.Textarea, atom.Select, atom.Svg:
				if kind == html.StartTagToken {
					skip = token.DataAtom
				}
			case atom.Ul, atom.Ol:
				if start {
					apart("\n\n")
					lists++
				} else {
					lists = max(lists-1, 0)
					apart("\n\n")
				}
			case atom.Li:
				apart("\n")
				if start {
					write("- ")
				}
			case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Table, atom.Blockquote:
				// The first paragraph of a point stays beside its dash.
				if !strings.HasSuffix(out.String(), "- ") || gap != "" {
					apart("\n\n")
				}
			case atom.Div, atom.Tr, atom.Section, atom.Article, atom.Br, atom.Hr:
				if !strings.HasSuffix(out.String(), "- ") || gap != "" {
					apart("\n")
				}
			case atom.Td, atom.Th:
				apart(" ")
			}
		}
	}
	if !seen {
		return source
	}
	return out.String()
}

// block is a paragraph or a list.
type block struct {
	Text string   `json:"text,omitempty"`
	List []string `json:"list,omitempty"`
}

// blocks reads a text as the public page shows it: an empty line starts a paragraph, and lines
// that start with a dash, a star or a dot and a space are a list.
func blocks(text string) []block {
	all := []block{}
	var lines []string
	end := func() {
		if len(lines) > 0 {
			all = append(all, block{Text: strings.Join(lines, "\n")})
		}
		lines = nil
	}
	list := false
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		point, is := "", line == "-" || line == "*" || line == "•"
		for _, mark := range []string{"- ", "* ", "• "} {
			if rest, found := strings.CutPrefix(line, mark); found {
				point, is = strings.TrimSpace(rest), true
			}
		}
		switch {
		case is:
			end()
			if point == "" {
				continue
			}
			if !list {
				all = append(all, block{})
			}
			last := &all[len(all)-1]
			last.List = append(last.List, point)
		case line == "":
			end()
		default:
			lines = append(lines, line)
		}
		list = is
	}
	end()
	return all
}
