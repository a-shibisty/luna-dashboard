package site

import (
	"html"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Markdown renders the subset of Markdown the guides use: headings (with
// ids for links), paragraphs, lists (nested by two spaces), fenced code,
// block quotes (notes), tables, rules, and inline code, bold, italic and
// links, and pictures of the dashboard's own on a line of their own
// (![caption](/assets/site/name.png)). Every text is escaped: the guides
// are text, not HTML.
func Markdown(src string) template.HTML {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); {
		line := lines[i]
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			i++
		case strings.HasPrefix(t, "```"):
			lang := strings.TrimSpace(strings.TrimPrefix(t, "```"))
			i++
			var code []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				code = append(code, lines[i])
				i++
			}
			i++ // the closing fence
			b.WriteString("<pre><code")
			if lang != "" {
				b.WriteString(` class="language-` + html.EscapeString(lang) + `"`)
			}
			b.WriteString(">" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case heading.MatchString(t):
			m := heading.FindStringSubmatch(t)
			n := string(rune('0' + len(m[1])))
			b.WriteString("<h" + n + ` id="` + Anchor(m[2]) + `">` + inline(m[2]) + "</h" + n + ">\n")
			i++
		case t == "---" || t == "***":
			b.WriteString("<hr>\n")
			i++
		case strings.HasPrefix(t, ">"):
			var quote []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				quote = append(quote, strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">"), " "))
				i++
			}
			b.WriteString(`<blockquote class="note">` + string(Markdown(strings.Join(quote, "\n"))) + "</blockquote>\n")
		case strings.HasPrefix(t, "|") && i+1 < len(lines) && tableRule.MatchString(strings.TrimSpace(lines[i+1])):
			head := cells(t)
			i += 2
			b.WriteString(`<div class="table-wrap"><table><thead><tr>`)
			for _, c := range head {
				b.WriteString("<th>" + inline(c) + "</th>")
			}
			b.WriteString("</tr></thead><tbody>\n")
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
				b.WriteString("<tr>")
				for _, c := range cells(strings.TrimSpace(lines[i])) {
					b.WriteString("<td>" + inline(c) + "</td>")
				}
				b.WriteString("</tr>\n")
				i++
			}
			b.WriteString("</tbody></table></div>\n")
		case listItem.MatchString(line):
			i = list(&b, lines, i, indent(line))
		case figure.MatchString(t):
			// A picture of the dashboard's own (a screenshot, a diagram), on a
			// line of its own: ![what it shows](/assets/site/name.png).
			m := figure.FindStringSubmatch(t)
			// A picture comes twice, for the light and the dark theme
			// (shot.en.webp and shot.en.dark.webp); the styles show the one
			// of the page's theme, and the browser loads only that one. Each
			// sits in a frame of the column's width and the picture's own
			// proportions, where the wheel zooms it and a drag moves it
			// (resources/site/zoom.js; without the script it is a plain picture).
			alt := html.EscapeString(m[1])
			b.WriteString(`<figure class="shot">`)
			for _, theme := range []string{"light", "dark"} {
				src := m[2]
				if theme == "dark" {
					dot := strings.LastIndex(src, ".")
					src = src[:dot] + ".dark" + src[dot:]
				}
				b.WriteString(`<div class="zoom ` + theme + `" tabindex="0"><img src="` + html.EscapeString(src) + `" alt="` + alt + `" loading="lazy" decoding="async"></div>`)
			}
			b.WriteString(`<figcaption>` + inline(m[1]) + "</figcaption></figure>\n")
			i++
		default:
			var para []string
			for i < len(lines) {
				l := strings.TrimSpace(lines[i])
				if l == "" || strings.HasPrefix(l, "```") || heading.MatchString(l) || figure.MatchString(l) || strings.HasPrefix(l, ">") || listItem.MatchString(lines[i]) || (strings.HasPrefix(l, "|") && len(para) == 0) {
					break
				}
				para = append(para, l)
				i++
			}
			b.WriteString("<p>" + inline(strings.Join(para, " ")) + "</p>\n")
		}
	}
	return template.HTML(b.String())
}

var (
	heading  = regexp.MustCompile(`^(#{1,4})\s+(.+?)\s*#*$`)
	listItem = regexp.MustCompile(`^(\s*)([-*]|\d+[.)])\s+`)
	// figure: only the dashboard's own pictures (nothing from elsewhere is loaded into a guide).
	figure    = regexp.MustCompile(`^!\[([^\]]*)\]\((/assets/site/[a-z0-9][a-z0-9.-]*\.(?:png|webp|svg))\)$`)
	tableRule = regexp.MustCompile(`^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?$`)
)

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// list writes the list that starts at lines[i] (items at this indent; deeper
// ones are nested lists, other indented lines continue the item).
func list(b *strings.Builder, lines []string, i, depth int) int {
	m := listItem.FindStringSubmatch(lines[i])
	tag := "ul"
	if m[2] != "-" && m[2] != "*" {
		tag = "ol"
	}
	b.WriteString("<" + tag + ">\n")
	for i < len(lines) {
		line := lines[i]
		m := listItem.FindStringSubmatch(line)
		if m == nil || indent(line) != depth {
			break
		}
		text := []string{strings.TrimSpace(line[len(m[0]):])}
		i++
		var sub strings.Builder
		for i < len(lines) {
			l := lines[i]
			if strings.TrimSpace(l) == "" {
				// A blank line ends the item unless the list goes on.
				if i+1 < len(lines) && indent(lines[i+1]) > depth && listItem.MatchString(lines[i+1]) {
					i++
					continue
				}
				break
			}
			if listItem.MatchString(l) {
				if indent(l) > depth {
					i = list(&sub, lines, i, indent(l))
					continue
				}
				break
			}
			if indent(l) <= depth {
				break
			}
			text = append(text, strings.TrimSpace(l))
			i++
		}
		b.WriteString("<li>" + inline(strings.Join(text, " ")) + sub.String() + "</li>\n")
		// A blank line between items of the same list.
		if i+1 < len(lines) && strings.TrimSpace(lines[i]) == "" && listItem.MatchString(lines[i+1]) && indent(lines[i+1]) == depth {
			i++
		}
	}
	b.WriteString("</" + tag + ">\n")
	return i
}

func cells(row string) []string {
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	// A \| inside a cell is a bar, not a border.
	parts := strings.Split(strings.ReplaceAll(row, `\|`, "\x00"), "|")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.TrimSpace(p), "\x00", "|")
	}
	return parts
}

var (
	codeSpan = regexp.MustCompile("`([^`]+)`")
	link     = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	bold     = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	italic   = regexp.MustCompile(`(^|[^\w*])\*([^*\s][^*]*)\*`)
)

// inline renders code spans, links, bold and italic in escaped text. Code
// spans are set aside first so nothing inside them is formatted.
func inline(s string) string {
	var codes []string
	s = codeSpan.ReplaceAllStringFunc(s, func(m string) string {
		codes = append(codes, "<code>"+html.EscapeString(m[1:len(m)-1])+"</code>")
		return "\x01" + strconv.Itoa(len(codes)-1) + "\x02"
	})
	s = html.EscapeString(s)
	s = link.ReplaceAllStringFunc(s, func(m string) string {
		p := link.FindStringSubmatch(m)
		href := html.UnescapeString(p[2])
		if !safeHref(href) {
			return p[1]
		}
		attrs := ""
		if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
			attrs = ` rel="noopener"`
		}
		return `<a href="` + html.EscapeString(href) + `"` + attrs + ">" + p[1] + "</a>"
	})
	s = bold.ReplaceAllString(s, "<strong>$1</strong>")
	s = italic.ReplaceAllString(s, "$1<em>$2</em>")
	for i, c := range codes {
		s = strings.Replace(s, "\x01"+strconv.Itoa(i)+"\x02", c, 1)
	}
	return s
}

func safeHref(h string) bool {
	return strings.HasPrefix(h, "/") || strings.HasPrefix(h, "#") || strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "mailto:")
}

// Anchor is a heading's id: its letters and digits, lower case, joined by
// dashes (Cyrillic kept).
func Anchor(s string) string {
	s = codeSpan.ReplaceAllString(s, "$1")
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}
