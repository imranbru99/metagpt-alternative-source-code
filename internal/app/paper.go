package app

import (
	"fmt"
	"html"
	"slices"
	"strings"
)

// Paper is a document as text that can be written to a file and read again.
type Paper struct {
	Title, Intro string
	Entries      []Entry
}

func guard(s string) string {
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") || strings.HasPrefix(t, "\\") || strings.HasPrefix(t, "From:") || strings.HasPrefix(t, "Effort:") || isLabel(t) {
			ls[i] = "\\" + t
		}
	}
	return strings.Join(ls, "\n")
}

func isLabel(s string) bool {
	return strings.HasSuffix(s, ":") && slices.ContainsFunc(Kinds, func(k Kind) bool { return k.Lines != "" && k.Lines+":" == s })
}

// WritePaper writes a document as Markdown.
func WritePaper(p Paper, kinds map[string]string) string {
	b := strings.Builder{}
	b.WriteString("# " + p.Title + "\n")
	if p.Intro != "" {
		b.WriteString("\n" + guard(p.Intro) + "\n")
	}
	for _, e := range p.Entries {
		b.WriteString("\n## " + e.No() + " " + e.Title + "\n")
		if e.Body != "" {
			b.WriteString("\n" + guard(e.Body) + "\n")
		}
		if e.Lines != "" {
			b.WriteString("\n" + kindOf(kinds[e.Letter]).Lines + ":\n")
			for _, l := range lines(e.Lines) {
				b.WriteString("- " + l + "\n")
			}
		}
		if e.Effort > 0 {
			b.WriteString("\nEffort: " + hundredths(e.Effort) + " days\n")
		}
		if len(e.Links) > 0 {
			b.WriteString("\nFrom: " + strings.Join(e.Links, ", ") + "\n")
		}
	}
	return b.String()
}

const mostEntries = 5000

// ReadPaper reads a document from Markdown. An entry begins with ## and may start with a number such as R3. Without
// one it becomes an entry of the first sort. The numbers only tie the entries of the text to each other: every entry
// gets a new number when it is stored.
func ReadPaper(text string, holds []Shape) (Paper, error) {
	p := Paper{}
	if len(holds) == 0 {
		return p, userErr("This document holds no entries.")
	}
	var e *Entry
	body, list, inList := []string{}, []string{}, false
	flush := func() {
		t := clean(strings.Join(body, "\n"), 20000)
		if e == nil {
			p.Intro = t
		} else {
			e.Body, e.Lines = t, strings.Join(list, "\n")
			p.Entries = append(p.Entries, *e)
		}
		body, list, inList = nil, nil, false
	}
	for _, raw := range strings.Split(strings.ReplaceAll(clean(text, 4_000_000), "\r", ""), "\n") {
		l := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(l, "## "):
			flush()
			if len(p.Entries) >= mostEntries {
				return p, userErr(fmt.Sprintf("One import takes at most %d entries.", mostEntries))
			}
			e = &Entry{Letter: holds[0].Letter}
			head := strings.TrimSpace(l[3:])
			first, rest, _ := strings.Cut(head, " ")
			if m := noForm.FindStringSubmatch(strings.TrimSuffix(first, ":")); m != nil {
				if !slices.ContainsFunc(holds, func(h Shape) bool { return h.Letter == m[1] }) {
					known := []string{}
					for _, h := range holds {
						known = append(known, h.Letter+" ("+h.Name+")")
					}
					return p, userErr("“" + short(head) + "” begins with the letter " + m[1] + ". This document holds " + strings.Join(known, ", ") + ".")
				}
				e.Letter, e.N, head = m[1], Row{"n": m[2]}.I("n"), strings.TrimSpace(rest)
			}
			if e.Title = line(head, 200); e.Title == "" {
				return p, userErr("An entry has no title. Write it behind the ##.")
			}
		case strings.HasPrefix(l, "# ") && e == nil && p.Title == "":
			p.Title = line(l[2:], 200)
		case e != nil && isLabel(l):
			inList = true
		case e != nil && strings.HasPrefix(l, "Effort:"):
			n, ok := amount(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(l, "Effort:"), "days"), "day")))
			if !ok {
				return p, userErr("“" + short(l) + "” is not an effort. Write it like this: Effort: 2.5 days.")
			}
			e.Effort, inList = n, false
		case e != nil && strings.HasPrefix(l, "From:"):
			e.Links, inList = numbers(l[5:]), false
		case inList && l == "":
		case inList:
			for _, x := range lines(l) {
				list = append(list, line(x, 500))
			}
		default:
			body = append(body, strings.TrimPrefix(raw, "\\"))
		}
	}
	flush()
	if len(p.Entries) == 0 {
		return p, userErr("No entry was found. Each one begins with a line such as: ## Title")
	}
	return p, nil
}

// htmlPaper writes a document as a part of a page. Everything that people wrote is escaped.
func htmlPaper(b *strings.Builder, p Paper, kinds map[string]string, foot string) {
	esc := html.EscapeString
	fmt.Fprintf(b, "<section id=\"%s\"><h2 dir=\"auto\">%s</h2>\n", esc(fileName(p.Title, "document")), esc(p.Title))
	para := func(s string) {
		if s != "" {
			fmt.Fprintf(b, "<p dir=\"auto\">%s</p>\n", strings.ReplaceAll(esc(s), "\n", "<br>"))
		}
	}
	para(p.Intro)
	for _, e := range p.Entries {
		fmt.Fprintf(b, "<article id=\"%s\"><h3 dir=\"auto\"><b>%s</b> %s</h3>\n", e.No(), e.No(), esc(e.Title))
		para(e.Body)
		if e.Lines != "" {
			fmt.Fprintf(b, "<h4>%s</h4><ul>", kindOf(kinds[e.Letter]).Lines)
			for _, l := range lines(e.Lines) {
				fmt.Fprintf(b, "<li dir=\"auto\">%s</li>", esc(l))
			}
			b.WriteString("</ul>\n")
		}
		if e.Effort > 0 {
			fmt.Fprintf(b, "<p>Effort: %s days</p>\n", hundredths(e.Effort))
		}
		if len(e.Links) > 0 {
			b.WriteString("<p>From: ")
			for i, l := range e.Links {
				if i > 0 {
					b.WriteString(", ")
				}
				fmt.Fprintf(b, "<a href=\"#%s\">%s</a>", esc(l), esc(l))
			}
			b.WriteString("</p>\n")
		}
		b.WriteString("</article>\n")
	}
	fmt.Fprintf(b, "<footer>%s</footer></section>\n", esc(foot))
}
