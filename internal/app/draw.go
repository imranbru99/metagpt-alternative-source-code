package app

import (
	"fmt"
	"html"
	"slices"
	"sort"
	"strings"
)

// The drawings are plain SVG made on this server. Colours are written into the picture, so a saved file looks the same.
const (
	inkC   = "#1d2747"
	lineC  = "#5d6b94"
	threC  = "#c9811d"
	faceC  = "#ffffff"
	softC  = "#e8ecf7"
	paperC = "#f7f8fc"
	dimC   = "#566183"
)

// mostDrawn limits a drawing to what a person can still read. The lists always show everything.
const mostDrawn = 60

type canvas struct {
	strings.Builder
	w, h float64
}

func (c *canvas) f(s string, a ...any) { fmt.Fprintf(&c.Builder, s, a...) }

func (c *canvas) text(x, y float64, size int, fill, anchor, weight, s string) {
	c.f(`<text x="%.1f" y="%.1f" font-size="%d" fill="%s" text-anchor="%s" font-weight="%s" unicode-bidi="plaintext">%s</text>`, x, y, size, fill, anchor, weight, html.EscapeString(s))
}

// label is a text on top of lines.
func (c *canvas) label(x, y float64, s string) {
	c.f(`<text x="%.1f" y="%.1f" font-size="12" fill="%s" text-anchor="middle" unicode-bidi="plaintext" paint-order="stroke" stroke="%s" stroke-width="5" stroke-linejoin="round">%s</text>`, x, y, dimC, paperC, html.EscapeString(cutTo(s, 30)))
}

func (c *canvas) box(x, y, w, h float64, stroke string) {
	c.f(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="3" fill="%s" stroke="%s" stroke-width="1.4"/>`, x, y, w, h, faceC, stroke)
}

func (c *canvas) done(name string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" role="img" aria-label="%s" font-family="Inter,system-ui,sans-serif"><defs><marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 1L9 5L0 9z" fill="%s"/></marker></defs><rect width="100%%" height="100%%" fill="%s"/>%s</svg>`, c.w, c.h, c.w, c.h, html.EscapeString(name), lineC, paperC, c.String())
}

func cutTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// wrap breaks a text into at most n lines of about w characters.
func wrap(s string, w, n int) []string {
	out, cur := []string{}, ""
	for _, x := range strings.Fields(s) {
		if cur != "" && len([]rune(cur))+1+len([]rune(x)) > w {
			out = append(out, cur)
			cur = x
			continue
		}
		cur = strings.TrimSpace(cur + " " + x)
	}
	if out = append(out, cur); len(out) > n {
		out = append(out[:n-1], strings.Join(out[n-1:], " "))
	}
	for i := range out {
		out[i] = cutTo(out[i], w)
	}
	return out
}

// Tie is a line of a drawing from one entry to another.
type Tie struct{ From, To, Say string }

// ties reads the lines of parts and records: “C2: asks for” becomes a line to C2.
func ties(es []Entry) []Tie {
	have := map[string]bool{}
	for _, e := range es {
		have[e.No()] = true
	}
	out := []Tie{}
	for _, e := range es {
		for _, l := range lines(e.Lines) {
			to, say, _ := strings.Cut(l, ":")
			if to = strings.TrimSpace(to); have[to] {
				out = append(out, Tie{e.No(), to, strings.TrimSpace(say)})
			}
		}
	}
	return out
}

// columns puts every entry one column behind the entries that point to it. Lines that would close a circle are ignored.
func columns(es []Entry, ts []Tie) [][]int {
	idx, next := map[string]int{}, map[int][]int{}
	for i, e := range es {
		idx[e.No()] = i
	}
	for _, t := range ts {
		if t.From != t.To {
			next[idx[t.From]] = append(next[idx[t.From]], idx[t.To])
		}
	}
	col, state := make([]int, len(es)), make([]int, len(es))
	order := []int{}
	var visit func(int)
	keep := map[int][]int{}
	visit = func(i int) {
		state[i] = 1
		for _, n := range next[i] {
			if state[n] == 1 {
				continue // a line back, it is drawn but does not decide the place
			}
			keep[i] = append(keep[i], n)
			if state[n] == 0 {
				visit(n)
			}
		}
		state[i] = 2
		order = append(order, i)
	}
	in := make([]int, len(es))
	for _, t := range ts {
		if t.From != t.To {
			in[idx[t.To]]++
		}
	}
	for pass := range 2 {
		for i := range es {
			if state[i] == 0 && (pass == 1 || in[i] == 0) {
				visit(i)
			}
		}
	}
	most := 0
	for k := len(order) - 1; k >= 0; k-- {
		for _, n := range keep[order[k]] {
			col[n] = max(col[n], col[order[k]]+1)
			most = max(most, col[n])
		}
	}
	out := make([][]int, most+1)
	for i := range es {
		out[col[i]] = append(out[col[i]], i)
	}
	place := map[int]float64{}
	for k, c := range out {
		if k > 0 {
			mid := map[int]float64{}
			for _, i := range c {
				s, n := 0.0, 0.0
				for from, tos := range keep {
					if p, ok := place[from]; ok && slices.Contains(tos, i) {
						s, n = s+p, n+1
					}
				}
				if n > 0 {
					mid[i] = s / n
				}
			}
			sort.SliceStable(c, func(a, b int) bool {
				if mid[c[a]] != mid[c[b]] {
					return mid[c[a]] < mid[c[b]]
				}
				return c[a] < c[b]
			})
		}
		for y, i := range c {
			place[i] = float64(y) - float64(len(c)-1)/2
		}
	}
	return out
}

type spot struct{ x, y, w, h float64 }

func (c *canvas) tie(a, b spot, say string, k int) {
	switch {
	case a.x+a.w <= b.x: // to the right
		x1, y1, x2, y2 := a.x+a.w, a.y+a.h/2+float64(k%5-2)*5, b.x, b.y+b.h/2+float64(k%5-2)*4
		m := (x1 + x2) / 2
		c.f(`<path d="M%.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1f" fill="none" stroke="%s" stroke-width="1.4" marker-end="url(#arrow)"/>`, x1, y1, m, y1, m, y2, x2-2, y2, lineC)
		if say != "" {
			c.labels(x1+(x2-x1)*.5, y1+(y2-y1)*.5-6, say)
		}
	default: // in the same column or back
		x1, x2 := a.x+a.w*.35, b.x+b.w*.65
		y1, y2 := a.y+a.h, b.y+b.h
		low := max(y1, y2) + 34
		c.f(`<path d="M%.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1f" fill="none" stroke="%s" stroke-width="1.4" stroke-dasharray="2 4" marker-end="url(#arrow)"/>`, x1, y1, x1, low, x2, low, x2, y2+2, lineC)
		if say != "" {
			c.labels((x1+x2)/2, low-4, say)
		}
		c.h = max(c.h, low+16)
	}
}

// labels writes one line for every use, the last one at y.
func (c *canvas) labels(x, y float64, say string) {
	ls := strings.Split(say, "\n")
	for i, l := range ls {
		c.label(x, y-float64(len(ls)-1-i)*15, l)
	}
}

// bundle joins the lines between the same two boxes, so that their texts do not lie on top of each other.
func bundle(ts []Tie) []Tie {
	out, at := []Tie{}, map[[2]string]int{}
	for _, t := range ts {
		i, ok := at[[2]string{t.From, t.To}]
		switch {
		case !ok:
			at[[2]string{t.From, t.To}] = len(out)
			out = append(out, t)
		case t.Say == "" || strings.Count(out[i].Say, "\n") > 1:
		case out[i].Say == "":
			out[i].Say = t.Say
		default:
			out[i].Say += "\n" + t.Say
		}
	}
	return out
}

// DrawParts draws the parts of a design and which part uses which.
func DrawParts(es []Entry) string {
	es = es[:min(len(es), mostDrawn)]
	ts := ties(es)
	return drawBoxes("Parts and what they use", es, ts, func(e Entry) []string { return nil })
}

// DrawRecords draws the data model: records with their fields and relations.
func DrawRecords(es []Entry) string {
	es = es[:min(len(es), mostDrawn)]
	return drawBoxes("Data model", es, ties(es), func(e Entry) []string {
		out := []string{}
		for _, l := range lines(e.Lines) {
			to, _, _ := strings.Cut(l, ":")
			if !noForm.MatchString(strings.TrimSpace(to)) {
				out = append(out, l)
			}
		}
		if len(out) > 14 {
			out = append(out[:13], fmt.Sprintf("and %d more", len(out)-13))
		}
		return out
	})
}

func drawBoxes(name string, es []Entry, ts []Tie, rows func(Entry) []string) string {
	const bw, gx, gy, pad = 200.0, 150.0, 34.0, 28.0
	c := &canvas{}
	cols := columns(es, ts)
	high := make([]float64, len(es))
	tall := 0.0
	for _, col := range cols {
		h := 0.0
		for _, i := range col {
			high[i] = 34 + 16*float64(len(wrap(es[i].Title, 25, 2)))
			if r := rows(es[i]); len(r) > 0 {
				high[i] += 12 + 18*float64(len(r))
			}
			h += high[i] + gy
		}
		tall = max(tall, h-gy)
	}
	at := make([]spot, len(es))
	idx := map[string]int{}
	for k, col := range cols {
		h := -gy
		for _, i := range col {
			h += high[i] + gy
		}
		y := pad + (tall-h)/2
		for _, i := range col {
			at[i] = spot{pad + float64(k)*(bw+gx), y, bw, high[i]}
			idx[es[i].No()] = i
			y += high[i] + gy
		}
	}
	c.w, c.h = pad*2+float64(len(cols))*(bw+gx)-gx, tall+pad*2
	n := map[string]int{}
	for _, t := range bundle(ts) {
		n[t.From]++
		c.tie(at[idx[t.From]], at[idx[t.To]], t.Say, n[t.From])
	}
	for i, e := range es {
		p := at[i]
		c.box(p.x, p.y, p.w, p.h, inkC)
		c.text(p.x+12, p.y+20, 12, threC, "start", "700", e.No())
		y := p.y + 38
		for _, l := range wrap(e.Title, 25, 2) {
			c.text(p.x+12, y, 14, inkC, "start", "600", l)
			y += 16
		}
		if r := rows(e); len(r) > 0 {
			c.f(`<path d="M%.1f %.1fH%.1f" stroke="%s" stroke-dasharray="6 4"/>`, p.x, y-6, p.x+p.w, threC)
			y += 12
			for _, l := range r {
				a, b, _ := strings.Cut(l, ":")
				c.text(p.x+12, y, 12, inkC, "start", "500", cutTo(a, 16))
				c.text(p.x+p.w-12, y, 12, dimC, "end", "400", cutTo(strings.TrimSpace(b), 14))
				y += 18
			}
		}
	}
	return c.done(name)
}

// DrawFlow draws the steps between parts from top to bottom.
func DrawFlow(e Entry, parts []Entry) string {
	title := map[string]string{}
	for _, p := range parts {
		title[p.No()] = p.Title
	}
	type step struct{ a, b, say string }
	ss, who := []step{}, []string{}
	see := func(s string) {
		if !slices.Contains(who, s) {
			who = append(who, s)
		}
	}
	for _, l := range lines(e.Lines) {
		head, say, _ := strings.Cut(l, ":")
		a, b, ok := strings.Cut(head, ">")
		a, b = strings.TrimSpace(strings.TrimRight(a, "-= ")), strings.TrimSpace(b)
		if !ok || a == "" || b == "" {
			ss = append(ss, step{"", "", l})
			continue
		}
		see(a)
		see(b)
		ss = append(ss, step{a, b, strings.TrimSpace(say)})
		if len(ss) == mostDrawn || len(who) == 12 {
			break
		}
	}
	const gap, pad, rowH = 210.0, 24.0, 46.0
	c := &canvas{w: pad*2 + gap*float64(max(1, len(who))), h: 100 + rowH*float64(len(ss)) + 20}
	x := func(s string) float64 { return pad + gap/2 + gap*float64(slices.Index(who, s)) }
	for _, w := range who {
		c.f(`<path d="M%.1f 78V%.1f" stroke="%s" stroke-dasharray="6 5"/>`, x(w), c.h-16, threC)
		c.box(x(w)-88, 18, 176, 60, inkC)
		if t := title[w]; t != "" {
			c.text(x(w), 38, 12, threC, "middle", "700", w)
			for i, l := range wrap(t, 24, 2) {
				c.text(x(w), 54+float64(i)*15, 13, inkC, "middle", "600", l)
			}
		} else {
			c.text(x(w), 53, 13, inkC, "middle", "600", cutTo(w, 24))
		}
	}
	for i, s := range ss {
		y := 118 + rowH*float64(i)
		if s.a == "" {
			c.f(`<rect x="%.1f" y="%.1f" width="%.1f" height="24" fill="%s"/>`, pad, y-18, c.w-2*pad, softC)
			c.text(c.w/2, y-2, 12, inkC, "middle", "400", cutTo(s.say, int(c.w/8)))
			continue
		}
		x1, x2 := x(s.a), x(s.b)
		say := fmt.Sprintf("%d. %s", i+1, s.say)
		if s.a == s.b {
			c.f(`<path d="M%.1f %.1fh44v14h-42" fill="none" stroke="%s" stroke-width="1.5" marker-end="url(#arrow)"/>`, x1, y-6, lineC)
			c.text(x1+50, y+2, 12, inkC, "start", "400", cutTo(say, 24))
			c.w = max(c.w, x1+gap+20)
			continue
		}
		d := -2.0
		if x2 < x1 {
			d = 2
		}
		c.f(`<path d="M%.1f %.1fH%.1f" fill="none" stroke="%s" stroke-width="1.5" marker-end="url(#arrow)"/>`, x1, y, x2+d, lineC)
		n := int(max(x1-x2, x2-x1) / 7)
		c.f(`<text x="%.1f" y="%.1f" font-size="12" fill="%s" text-anchor="middle" paint-order="stroke" stroke="%s" stroke-width="5" unicode-bidi="plaintext">%s</text>`, (x1+x2)/2, y-7, inkC, paperC, html.EscapeString(cutTo(say, n)))
	}
	return c.done(e.No() + " " + e.Title)
}

// DrawPlan draws the tasks along the working days. Tasks on the critical path carry the thread.
func DrawPlan(ss []Step, end int64, days []string) string {
	if end == 0 {
		return ""
	}
	ss = slices.Clone(ss)
	sort.SliceStable(ss, func(a, b int) bool {
		if ss[a].Early != ss[b].Early {
			return ss[a].Early < ss[b].Early
		}
		return ss[a].Critical && !ss[b].Critical
	})
	if len(ss) > mostDrawn {
		sort.SliceStable(ss, func(a, b int) bool { return ss[a].Critical && !ss[b].Critical })
		ss = ss[:mostDrawn]
		sort.SliceStable(ss, func(a, b int) bool { return ss[a].Early < ss[b].Early })
	}
	const left, rowH, top = 260.0, 34.0, 44.0
	c := &canvas{w: 1120, h: top + rowH*float64(len(ss)) + 20}
	scale := (c.w - left - 40) / float64(end)
	step := int64(100)
	for float64(step)*scale < 46 {
		step *= 2
	}
	for d := int64(0); d <= end; d += step {
		x := left + float64(d)*scale
		c.f(`<path d="M%.1f 32V%.1f" stroke="%s"/>`, x, c.h-12, "#dde2f0")
		say := fmt.Sprintf("day %d", d/100+1)
		if i := int(d / 100); i < len(days) {
			say = days[i]
		}
		if x < c.w-50 {
			c.text(x+3, 24, 11, dimC, "start", "400", say)
		}
	}
	y := map[string]float64{}
	for i, s := range ss {
		y[s.No] = top + rowH*float64(i)
	}
	by := map[string]Step{}
	for _, s := range ss {
		by[s.No] = s
	}
	for _, s := range ss {
		for _, a := range s.After {
			p, ok := by[a]
			if !ok {
				continue
			}
			x1, y1, x2, y2 := left+float64(p.EarlyE)*scale, y[a]+11, left+float64(s.Early)*scale, y[s.No]+11
			col := "#aab4d0"
			if p.Critical && s.Critical && p.EarlyE == s.Early {
				col = threC
			}
			c.f(`<path d="M%.1f %.1fh5V%.1fH%.1f" fill="none" stroke="%s" stroke-width="1.3"/>`, x1, y1, y2, x2, col)
		}
	}
	for _, s := range ss {
		yy := y[s.No]
		c.text(14, yy+15, 12, threC, "start", "700", s.No)
		c.text(56, yy+15, 13, inkC, "start", "500", cutTo(s.Title, 27))
		x, w := left+float64(s.Early)*scale, max(3, float64(s.Effort)*scale)
		if s.Free > 0 {
			c.f(`<path d="M%.1f %.1fH%.1f" stroke="%s" stroke-width="1.4" stroke-dasharray="1 4"/>`, x+w, yy+11, x+w+float64(s.Free)*scale, lineC)
		}
		fill := "#8fa0cc"
		if s.Critical {
			fill = inkC
		}
		c.f(`<rect x="%.1f" y="%.1f" width="%.1f" height="22" rx="2" fill="%s"/>`, x, yy, w, fill)
		if s.Critical {
			c.f(`<path d="M%.1f %.1fH%.1f" stroke="#f0ad4a" stroke-width="2" stroke-dasharray="7 5"/>`, x+3, yy+18, x+w-3)
		}
		if s.State == "done" {
			c.text(x+w/2, yy+13, 11, faceC, "middle", "700", "done")
		}
	}
	return c.done("Work plan with critical path")
}
