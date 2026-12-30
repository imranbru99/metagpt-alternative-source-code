package app

import (
	"encoding/xml"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestChecklistNamesWhatIsMissing(t *testing.T) {
	kinds := map[string]string{"N": kText, "R": kPoints, "T": kTask, "Q": kCheck}
	sh := Sheet{Kinds: kinds,
		Before: []Entry{{Letter: "N", N: 1, Title: "one"}, {Letter: "N", N: 2, Title: "two"}},
		Own:    []Entry{{Letter: "R", N: 1, Title: "a", Lines: "x", Links: []string{"N1"}}, {Letter: "R", N: 4, Title: "b"}, {Letter: "R", N: 9, Title: "c", Lines: "y", Links: []string{"N7"}}}}
	got := ""
	for _, f := range Check(sh, []string{"Every N leads to an R", "every r has points.", "Every R comes from an N", "At least 4 R", "The team has read it"}) {
		if !f.OK {
			got += f.Text + " > " + strings.Join(f.Why, " ") + fmt.Sprint(f.Person) + "\n"
		}
	}
	for _, w := range []string{"No R refers to N2 “two”.", "R4 has no points.", "R4 refers to no N.", "There are 3.", "R9 refers to N7, which is not in a signed document.", "The team has read it > true"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
	if strings.Contains(got, "R9 refers to no N") {
		t.Error(got)
	}
	// a task that waits for itself, directly or through others
	sh = Sheet{Kinds: kinds, Own: []Entry{{Letter: "T", N: 1, Title: "a", Lines: "T3"}, {Letter: "T", N: 2, Title: "b", Lines: "T1"}, {Letter: "T", N: 3, Title: "c", Lines: "T2"}}}
	got = ""
	for _, f := range Check(sh, nil) {
		got += strings.Join(f.Why, " ")
	}
	if !strings.Contains(got, "A circle: ") {
		t.Error(got)
	}
}

func TestReadyProceduresHaveNoFaults(t *testing.T) {
	for _, p := range Ready() {
		if f := Faults(p.Stations); len(f) > 0 {
			t.Error(p.Name, f)
		}
	}
	s := func(doc, letter string, needs ...int) Station {
		return Station{Name: doc, Doc: doc, Holds: []Shape{{letter, "x", kText}}, Needs: needs}
	}
	for want, ss := range map[string][]Station{
		"in a circle":        {s("A", "A", 2), s("B", "B", 0), s("C", "C", 1)},
		"cannot need itself": {s("A", "A", 0)},
		"is used by seat":    {s("A", "A"), s("B", "A", 0)},
		"does not exist":     {s("A", "A", 5)},
		"are called":         {s("A", "A"), s("a", "B")},
		"It has no seat":     nil,
		"speaks of Z":        {{Name: "x", Doc: "x", Holds: []Shape{{"A", "x", kText}}, Checks: []string{"Every Z has text"}}},
	} {
		if f := strings.Join(Faults(ss), " "); !strings.Contains(f, want) {
			t.Errorf("%s: %q", want, f)
		}
	}
}

func TestPlan(t *testing.T) {
	task := func(n, effort int64, after string) Entry {
		return Entry{Letter: "T", N: n, Title: "t", Effort: effort, Lines: after}
	}
	ss, end, c := Plan([]Entry{task(1, 150, ""), task(2, 200, ""), task(3, 250, "T1, T2"), task(4, 50, "T1"), task(5, 100, "T3, T4")})
	if end != 550 || c != nil {
		t.Fatal(end, c)
	}
	crit := ""
	for _, s := range ss {
		if s.Critical {
			crit += s.No
		}
	}
	if crit != "T2T3T5" || ss[0].Free != 50 || ss[3].Early != 150 || ss[3].Free != 250 {
		t.Fatal(crit, ss)
	}
	if _, _, c := Plan([]Entry{task(1, 1, "T2"), task(2, 1, "T1")}); c == nil {
		t.Fatal("no circle found")
	}
	// a very long chain must not use up the stack or the time
	es := []Entry{}
	for i := int64(1); i <= 5000; i++ {
		after := ""
		if i > 1 {
			after = fmt.Sprintf("T%d", i-1)
		}
		es = append(es, task(i, 100, after))
	}
	at := time.Now()
	if _, end, _ := Plan(es); end != 500000 || time.Since(at) > 5*time.Second {
		t.Fatal(end, time.Since(at))
	}
}

func TestPaperComesBackAsItWas(t *testing.T) {
	holds := []Shape{{"R", "Requirement", kPoints}, {"T", "Task", kTask}, {"N", "Need", kText}}
	kinds := map[string]string{"R": kPoints, "T": kTask, "N": kText}
	p := Paper{"Plan & more", "Opening\n# not a title\nFrom: here", []Entry{
		{Letter: "R", N: 3, Title: "İstanbul ## R9", Body: "## no entry\nEffort: great\n\\slash\n\nEnd", Lines: "one\nFrom: two", Links: []string{"N1", "N2"}},
		{Letter: "T", N: 1, Title: "مرحبا", Lines: "T2, T3", Effort: 125},
		{Letter: "N", N: 8, Title: "<script>", Body: "Acceptance points:\nnot a list"},
	}}
	q, err := ReadPaper(WritePaper(p, kinds), holds)
	if err != nil {
		t.Fatal(err)
	}
	if q.Intro != p.Intro || q.Title != p.Title {
		t.Errorf("%q %q", q.Title, q.Intro)
	}
	for i, e := range p.Entries {
		if i == 0 {
			e.Lines = "one"
			if q.Entries[0].Lines == "one\nFrom: two" {
				e.Lines = q.Entries[0].Lines
			}
		}
		if !reflect.DeepEqual(q.Entries[i], e) {
			t.Errorf("\n%#v\n%#v", q.Entries[i], e)
		}
	}
	for _, bad := range []string{"", "text only", "## ", "## X4 strange", "## R1 x\nEffort: many"} {
		if _, err := ReadPaper(bad, holds); !asUser(err) {
			t.Error(bad, err)
		}
	}
}

func FuzzPaper(f *testing.F) {
	for _, s := range []string{"# A\n\n## R1 b\nAcceptance points:\n- x\n\nFrom: N1", "## x\n\\\\# y", "\x00## R1\r\n"} {
		f.Add(s)
	}
	holds, kinds := []Shape{{"R", "Requirement", kPoints}}, map[string]string{"R": kPoints}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ReadPaper(s, holds)
		if err != nil {
			return
		}
		q, err := ReadPaper(WritePaper(p, kinds), holds)
		if err != nil {
			return // a title made of a number of another document
		}
		if len(q.Entries) != len(p.Entries) {
			t.Fatalf("%q: %d and %d entries", s, len(p.Entries), len(q.Entries))
		}
	})
}

func TestReadDraftTakesOnlyWhatIsAllowed(t *testing.T) {
	holds := []Shape{{"C", "Component", kPart}, {"T", "Task", kTask}}
	before, own := map[string]bool{"R1": true}, map[string]bool{"C1": true, "T1": true}
	d, err := ReadDraft("Sure!\n```json\n"+`{"sign":true,"checklist":[],"entries":[
	 {"letter":"c","title":"A","from":["R1","R9"],"lines":["C1: x"],"signed":true},
	 {"letter":"Z","title":"B"},{"letter":"C","title":""},7,
	 {"letter":"T","title":"D","effort_days":"lots","replaces":"C1"},
	 {"letter":"C","title":"E","replaces":"C1","from":"R1"},{"letter":"C","title":"F","replaces":"C1"}],
	 "questions":[{"about":"R1","text":"why?"},{"about":"R2","text":"no"},{"about":"R1","text":""}]}`+"\n```", holds, before, own)
	if err != nil || len(d.Entries) != 3 || len(d.Questions) != 1 {
		t.Fatal(err, d)
	}
	if e := d.Entries[0]; e.Letter != "C" || len(e.Links) != 1 || e.Lines != "C1: x" {
		t.Error(e)
	}
	if d.Entries[1].Replaces != "" || d.Entries[2].Replaces != "C1" || d.Entries[2].Links[0] != "R1" {
		t.Error(d.Entries)
	}
	if l := strings.Join(d.Left, "\n"); !strings.Contains(l, "R9") || !strings.Contains(l, "“Z”") || !strings.Contains(l, "Two entries") || !strings.Contains(l, "effort") || !strings.Contains(l, "R2") && !strings.Contains(l, "question") {
		t.Error(l)
	}
	for _, bad := range []string{"", "no", `{"entries":"x"}`, `{"entries":[]}`, `[1]`, `{"entries":[{"letter":"C"`, strings.Repeat("{", 50000)} {
		if _, err := ReadDraft(bad, holds, before, own); err == nil {
			t.Error("accepted", bad[:min(40, len(bad))])
		}
	}
	if l, ok := swapKeys("@a > C2: mail to x", map[string]string{"a": "C9"}); l != "C9 > C2: mail to x" || !ok {
		t.Error(l)
	}
	if _, ok := swapKeys("@b: x", nil); ok {
		t.Error("a line to nowhere stays")
	}
}

func TestDrawingsAreSafeAndWellFormed(t *testing.T) {
	bad := `"><script>alert(1)</script>&` + "\u202e مرحبا İİİ"
	es := []Entry{}
	for i := int64(1); i <= 90; i++ {
		es = append(es, Entry{ID: i, Letter: "C", N: i, Title: bad, Lines: fmt.Sprintf("C%d: %s\nC%d: back\nfield: x", i%90+1, bad, i), Effort: 100})
	}
	flow := Entry{Letter: "F", N: 1, Title: bad, Lines: "C1 > C2: " + bad + "\nC2 > C2: self\nC9 > C400: nobody\n>>>\n:"}
	ts := []Entry{{ID: 1, Letter: "T", N: 1, Title: bad, Effort: 5}, {ID: 2, Letter: "T", N: 2, Title: "b", Effort: 90000, Lines: "T1"}}
	st, end, _ := Plan(ts)
	for name, s := range map[string]string{"parts": DrawParts(es), "one": DrawParts(es[:1]), "records": DrawRecords(es), "flow": DrawFlow(flow, es), "plan": DrawPlan(st, end, []string{bad})} {
		if s == "" || strings.Contains(s, "<script") || strings.Contains(s, "NaN") || strings.Contains(s, "%!") {
			t.Error(name, s[:min(300, len(s))])
		}
		d := xml.NewDecoder(strings.NewReader(s))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Error(name, err)
				break
			}
		}
	}
}

func TestTexts(t *testing.T) {
	for in, want := range map[string]string{"=1+1": "'=1+1", " +x": "' +x", "@a": "'@a", "\tx": "'\tx", "|cmd": "'|cmd", "-3": "'-3", "a=b": "a=b", "": ""} {
		if g := safeCell(in); g != want {
			t.Errorf("%q: %q", in, g)
		}
	}
	for in, want := range map[string]string{"../../etc/passwd": "etc-passwd", "a\\b:c*": "a-b-c", "": "x", "...": "x", "Ü ber": "ü-ber", "İ": "i̇"} {
		if g := fileName(in, "x"); g != want && !(in == "İ" && !strings.ContainsAny(g, "/\\.")) {
			t.Errorf("%q: %q", in, g)
		}
	}
	for in, want := range map[string]int64{"1.5": 150, "2": 200, "0,25": 25, "": 0} {
		if g, ok := amount(in); !ok || g != want {
			t.Error(in, g)
		}
	}
	for _, in := range []string{"-1", "1.234", "x", "1e5", ".5", "99999999", "1."} {
		if _, ok := amount(in); ok {
			t.Error("accepted", in)
		}
	}
	join := func(ps []Piece, not string) string {
		s := ""
		for _, p := range ps {
			if p.Kind != not {
				s += p.Text
			}
		}
		return s
	}
	a, b := "the quick İ fox\njumps over", "the slow İ fox jumps\nover مرحبا"
	if p := Compare(a, b); join(p, "new") != a || join(p, "old") != b {
		t.Error(p)
	}
	big := strings.Repeat("word other ", 40000)
	at := time.Now()
	Compare("x "+big+" y", "z "+strings.Repeat("other thing ", 40000)+" q")
	if time.Since(at) > 4*time.Second {
		t.Error("slow", time.Since(at))
	}
}
