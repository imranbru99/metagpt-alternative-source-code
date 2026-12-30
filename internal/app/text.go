package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// clean removes characters that could hide something or turn the reading direction, and limits the length.
func clean(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C, r == 0xFEFF, r == 0x200B, r == 0x2060:
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return strings.TrimSpace(s)
}

// line is clean for a text that has to stay on one line.
func line(s string, n int) string { return strings.Join(strings.Fields(clean(s, n)), " ") }

// lines splits a text into its lines without bullets and empty lines.
func lines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		for _, b := range []string{"- ", "* ", "• "} {
			l = strings.TrimSpace(strings.TrimPrefix(l, b))
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return strings.TrimSpace(string(r[:59])) + "…"
	}
	return s
}

func plural(n int64, w string) string {
	if n == 1 {
		return "1 " + w
	}
	if strings.HasSuffix(w, "y") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(w, "y"))
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func clamp(n, lo, hi int64) int64 { return max(lo, min(hi, n)) }

const dayForm = "2006-01-02"

func dayOf(at int64) string { return time.Unix(at, 0).UTC().Format(dayForm) }

func validDay(s string) bool {
	t, err := time.Parse(dayForm, s)
	return err == nil && t.Year() >= 2000 && t.Year() < 2200
}

func sayDay(s string) string {
	t, err := time.Parse(dayForm, s)
	if err != nil {
		return ""
	}
	return t.Format("2 Jan 2006")
}

// amount reads a decimal number with at most two places as hundredths.
func amount(s string) (int64, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if s == "" {
		return 0, true
	}
	a, b, dot := strings.Cut(s, ".")
	if a == "" || len(a) > 7 || dot && (b == "" || len(b) > 2) {
		return 0, false
	}
	for _, r := range a + b {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, _ := strconv.ParseInt(a+(b + "00")[:2], 10, 64)
	return n, true
}

// hundredths writes an amount without useless zeros.
func hundredths(n int64) string {
	s := fmt.Sprintf("%d.%02d", n/100, n%100)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// safeCell stops spreadsheet programs from running a text as a formula.
func safeCell(s string) string {
	if t := strings.TrimLeft(s, " \t\r\n"); t != "" && strings.ContainsRune("=+-@|%", rune(t[0])) || s != "" && strings.ContainsRune("\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

func safeRow(rec ...string) []string {
	for i, s := range rec {
		rec[i] = safeCell(s)
	}
	return rec
}

// fileName makes a harmless name for a file out of a title.
func fileName(s string, or string) string {
	b := strings.Builder{}
	dash := false
	for _, r := range strings.ToLower(clean(s, 200)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			if b.Len() > 60 {
				break
			}
			continue
		}
		dash = true
	}
	if b.Len() == 0 {
		return or
	}
	return b.String()
}

// Piece is a part of a comparison: the same in both texts, only in the old or only in the new one.
type Piece struct {
	Text string
	Kind string // same, old, new
}

func tokens(s string) []string {
	out, cur, space := []string{}, strings.Builder{}, false
	for _, r := range s {
		sp := unicode.IsSpace(r)
		if cur.Len() > 0 && (sp != space || r == '\n') {
			out = append(out, cur.String())
			cur.Reset()
		}
		space = sp
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// Compare shows the difference between two texts word by word.
func Compare(was, now string) []Piece {
	a, b := tokens(was), tokens(now)
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	out := []Piece{}
	put := func(kind string, ts ...string) {
		t := strings.Join(ts, "")
		if t == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Kind == kind {
			out[n-1].Text += t
			return
		}
		out = append(out, Piece{t, kind})
	}
	put("same", a[:head]...)
	x, y := a[head:len(a)-tail], b[head:len(b)-tail]
	if len(x)*len(y) > 4_000_000 {
		put("old", x...)
		put("new", y...)
	} else {
		w := len(y) + 1
		t := make([]int32, (len(x)+1)*w)
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					t[i*w+j] = t[(i+1)*w+j+1] + 1
				} else {
					t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(x) || j < len(y) {
			switch {
			case i < len(x) && j < len(y) && x[i] == y[j]:
				put("same", x[i])
				i, j = i+1, j+1
			case j == len(y) || i < len(x) && t[(i+1)*w+j] >= t[i*w+j+1]:
				put("old", x[i])
				i++
			default:
				put("new", y[j])
				j++
			}
		}
	}
	put("same", b[len(b)-tail:]...)
	return out
}
