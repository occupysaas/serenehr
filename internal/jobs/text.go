package jobs

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// elements say that a text is HTML. Other words in angle brackets, such as <name>, don't.
var elements = map[atom.Atom]bool{}

func init() {
	for _, a := range []atom.Atom{atom.A, atom.Article, atom.Aside, atom.B, atom.Blockquote, atom.Body, atom.Br, atom.Center, atom.Dd, atom.Div, atom.Dl, atom.Dt, atom.Em, atom.Font,
		atom.Footer, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Header, atom.Hr, atom.Html, atom.I, atom.Iframe, atom.Img, atom.Li, atom.Main, atom.Ol, atom.P, atom.Pre,
		atom.Script, atom.Section, atom.Small, atom.Span, atom.Strong, atom.Style, atom.Svg, atom.Table, atom.Tbody, atom.Td, atom.Th, atom.Thead, atom.Tr, atom.U, atom.Ul} {
		elements[a] = true
	}
}

// ends finds out whether an element that starts before at ends later.
func ends(source string, at int, name string) bool {
	for {
		next := strings.Index(source[at:], "</")
		if next < 0 {
			return false
		}
		at += next + 2
		if len(source)-at >= len(name) && strings.EqualFold(source[at:at+len(name)], name) {
			return true
		}
	}
}

// plain turns HTML into text with paragraphs and lists. A text without HTML stays as it is.
func plain(source string) string {
	var out strings.Builder
	var seen bool      // any HTML
	var skip atom.Atom // the element whose content nobody should read
	var lists int
	at := 0                         // how much was read
	endless := map[atom.Atom]bool{} // elements that don't end from here on
	gap := ""                       // what comes before the next word: nothing, a space or new lines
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
		at += len(z.Raw())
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
			if elements[token.DataAtom] {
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
				if kind != html.StartTagToken {
					continue
				}
				// Whatever comes after one that never ends would be lost. Code isn't for readers anyway.
				code := token.DataAtom == atom.Script || token.DataAtom == atom.Style
				if !code && !endless[token.DataAtom] {
					endless[token.DataAtom] = !ends(source, at, token.Data)
				}
				if code || !endless[token.DataAtom] {
					skip = token.DataAtom
				} else {
					z.NextIsNotRawText()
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
			case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Table, atom.Blockquote, atom.Dl, atom.Pre:
				// The first paragraph of a point stays beside its dash.
				if !strings.HasSuffix(out.String(), "- ") || gap != "" {
					apart("\n\n")
				}
			case atom.Div, atom.Dt, atom.Dd, atom.Main, atom.Header, atom.Footer, atom.Aside, atom.Figure, atom.Tr, atom.Section, atom.Article, atom.Br, atom.Hr:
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
