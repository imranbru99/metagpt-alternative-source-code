package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The kinds of entries a document can hold. They decide which fields an entry has and what can be drawn from it.
const (
	kText   = "text"
	kPoints = "points"
	kPart   = "part"
	kRecord = "record"
	kFlow   = "flow"
	kTask   = "task"
	kCheck  = "check"
)

// Kind describes a kind of entry to people.
type Kind struct{ Key, Name, Lines, Help string }

// Kinds lists all kinds in the order of the forms.
var Kinds = []Kind{
	{kText, "Text", "", "A title and a text."},
	{kPoints, "Text with acceptance points", "Acceptance points", "One point per line. Each says how anybody can tell that it is met."},
	{kPart, "Part that uses other parts", "Uses", "One line per part it uses: C2: asks for free berths. Drawn as a diagram."},
	{kRecord, "Record with fields", "Fields", "One field per line: length: metres. A line such as D2: belongs to is a relation. Drawn as a data model."},
	{kFlow, "Flow between parts", "Steps", "One step per line: C1 > C2: asks for free berths. Drawn as a sequence."},
	{kTask, "Task with effort", "Waits for", "The numbers of the tasks that must be finished first: T1, T2. Drawn as a plan with its critical path."},
	{kCheck, "Case with a result", "Expected", "What must happen, one line each. The result is noted later: passed or failed."},
}

func kindOf(k string) Kind {
	for _, x := range Kinds {
		if x.Key == k {
			return x
		}
	}
	return Kind{}
}

// Shape is one sort of entry in a document, for example R for requirements.
type Shape struct {
	Letter string `json:"letter"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

// Station is one seat of a procedure and the document it delivers.
type Station struct {
	Name   string   `json:"name"`
	Duty   string   `json:"duty"`
	Doc    string   `json:"doc"`
	Holds  []Shape  `json:"holds"`
	Needs  []int    `json:"needs"`
	Checks []string `json:"checks"`
}

// Entry is one numbered piece of a document.
type Entry struct {
	ID     int64    `json:"id"`
	Letter string   `json:"letter"`
	N      int64    `json:"n"`
	Title  string   `json:"title"`
	Body   string   `json:"body,omitempty"`
	Lines  string   `json:"lines,omitempty"`
	Effort int64    `json:"effort,omitempty"` // hundredths of a day
	Links  []string `json:"links,omitempty"`  // numbers of entries in earlier documents
	State  string   `json:"-"`                // done, passed or failed; not part of the signed text
	Row    Row      `json:"-"`
}

// No is the number people use, such as R7.
func (e Entry) No() string { return e.Letter + strconv.FormatInt(e.N, 10) }

// Days is the effort for people.
func (e Entry) Days() string { return hundredths(e.Effort) }

// say writes the content of an entry without its links, for comparing and for reading.
func (e Entry) say() string {
	s := e.Title
	if e.Body != "" {
		s += "\n" + e.Body
	}
	if e.Lines != "" {
		s += "\n" + e.Lines
	}
	if e.Effort > 0 {
		s += "\n" + hundredths(e.Effort) + " days"
	}
	return s
}

func hashOf(intro string, es []Entry) (string, string) {
	b, _ := json.Marshal(struct {
		Intro   string  `json:"intro"`
		Entries []Entry `json:"entries"`
	}{intro, es})
	h := sha256.Sum256(b)
	return string(b), hex.EncodeToString(h[:])
}

func unpack(body string) (string, []Entry) {
	var x struct {
		Intro   string  `json:"intro"`
		Entries []Entry `json:"entries"`
	}
	_ = json.Unmarshal([]byte(body), &x)
	return x.Intro, x.Entries
}

// Change is the difference of one entry between two signed versions.
type Change struct {
	No, What string // added, removed, changed
	ID       int64
	Was, Now string
}

// Differences compares two states of a document entry by entry.
func Differences(was, now []Entry) []Change {
	old := map[int64]Entry{}
	for _, e := range was {
		old[e.ID] = e
	}
	out := []Change{}
	for _, e := range now {
		o, ok := old[e.ID]
		delete(old, e.ID)
		if !ok {
			out = append(out, Change{e.No(), "added", e.ID, "", e.say()})
		} else if o.say() != e.say() {
			out = append(out, Change{e.No(), "changed", e.ID, o.say(), e.say()})
		}
	}
	for _, e := range was {
		if _, gone := old[e.ID]; gone {
			out = append(out, Change{e.No(), "removed", e.ID, e.say(), ""})
		}
	}
	return out
}

var (
	letterForm = regexp.MustCompile(`^[A-Z]{1,2}$`)
	noForm     = regexp.MustCompile(`^([A-Z]{1,2})([1-9][0-9]{0,8})$`)
	refsForm   = regexp.MustCompile(`\b([A-Z]{1,2})([1-9][0-9]{0,8})\b`)
)

// numbers finds numbers such as R7 in a text, each once.
func numbers(s string) []string {
	out := []string{}
	for _, m := range refsForm.FindAllString(s, -1) {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// Rule is one line of a checklist. Lines the program understands are checked by it, all others are confirmed by a person.
type Rule struct {
	Text, Verb string // atleast, has, leads, comes, state; empty for a person
	N          int64
	A, B       string
}

var ruleForms = []struct {
	verb string
	re   *regexp.Regexp
}{
	{"atleast", regexp.MustCompile(`(?i)^at least (\d{1,4}) ([A-Za-z]{1,2})$`)},
	{"has", regexp.MustCompile(`(?i)^every ([A-Za-z]{1,2}) has (?:a |an )?(text|lines|points|steps|fields|effort|result)$`)},
	{"leads", regexp.MustCompile(`(?i)^every ([A-Za-z]{1,2}) leads to (?:a |an )?([A-Za-z]{1,2})$`)},
	{"comes", regexp.MustCompile(`(?i)^every ([A-Za-z]{1,2}) comes from (?:a |an )?([A-Za-z]{1,2})$`)},
	{"state", regexp.MustCompile(`(?i)^every ([A-Za-z]{1,2}) (?:is|has) (passed|done)$`)},
}

// ReadRule reads one line of a checklist.
func ReadRule(s string) Rule {
	s = strings.TrimSuffix(line(s, 300), ".")
	for _, f := range ruleForms {
		m := f.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		r := Rule{Text: s, Verb: f.verb, A: strings.ToUpper(m[1])}
		if f.verb == "atleast" {
			r.N, _ = strconv.ParseInt(m[1], 10, 64)
			r.A = strings.ToUpper(m[2])
		} else {
			r.B = m[2]
			if f.verb == "leads" || f.verb == "comes" {
				r.B = strings.ToUpper(m[2])
			} else {
				r.B = strings.ToLower(m[2])
			}
		}
		return r
	}
	return Rule{Text: s}
}

// Finding is the answer to one line of the checklist.
type Finding struct {
	Text   string
	OK     bool
	Person bool // a person has to confirm it when signing
	Why    []string
}

// Sheet is everything a checklist looks at: the working copy of a document and the signed documents before it.
type Sheet struct {
	Own    []Entry
	Before []Entry // signed entries of the documents this one needs
	Kinds  map[string]string
	// Questions, Doubts and Stale are counted by the caller.
	Questions, Doubts int64
	Stale             []string
}

const mostReasons = 12

func (f *Finding) miss(s string) {
	f.OK = false
	if len(f.Why) < mostReasons {
		f.Why = append(f.Why, s)
	} else if len(f.Why) == mostReasons {
		f.Why = append(f.Why, "and more")
	}
}

// Check goes through the checklist and says for each line what is missing, by number.
func Check(sh Sheet, checks []string) []Finding {
	out := []Finding{}
	own, all := map[string]Entry{}, map[string]Entry{}
	for _, e := range sh.Before {
		all[e.No()] = e
	}
	for _, e := range sh.Own {
		own[e.No()], all[e.No()] = e, e
	}
	base := func(text string, ok bool, why ...string) {
		f := Finding{Text: text, OK: ok}
		if !ok {
			f.Why = why
		}
		out = append(out, f)
	}
	base("The document has content", len(sh.Own) > 0, "It is empty.")
	base("No question about it is open", sh.Questions == 0, plural(sh.Questions, "question")+" waits for an answer.")
	base("Nothing is marked as possibly out of date", sh.Doubts == 0, plural(sh.Doubts, "mark")+" to settle.")
	base("It rests on the latest signed documents", len(sh.Stale) == 0, sh.Stale...)
	refs := Finding{Text: "Every number it mentions exists", OK: true}
	after := map[string][]string{}
	order := []string{}
	for _, e := range sh.Own {
		for _, l := range e.Links {
			if _, ok := all[l]; !ok {
				refs.miss(e.No() + " refers to " + l + ", which is not in a signed document.")
			}
		}
		k := sh.Kinds[e.Letter]
		if k != kPart && k != kFlow && k != kRecord && k != kTask {
			continue
		}
		for _, r := range refsIn(k, e.Lines) {
			t, ok := own[r]
			if !ok {
				refs.miss(e.No() + " refers to " + r + ", which is not in this document.")
			} else if k == kTask && sh.Kinds[t.Letter] != kTask {
				refs.miss(e.No() + " waits for " + r + ", which is not a task.")
			}
		}
		if k == kTask {
			after[e.No()] = refsIn(k, e.Lines)
			order = append(order, e.No())
		}
	}
	out = append(out, refs)
	if len(order) > 0 {
		c := Circle(order, after)
		base("No task waits for itself", c == nil, "A circle: "+strings.Join(c, " waits for ")+".")
	}
	for _, text := range checks {
		r := ReadRule(text)
		f := Finding{Text: r.Text, OK: true}
		if r.Verb == "" {
			f.Person, f.OK = true, false
			out = append(out, f)
			continue
		}
		of := func(letter string) []Entry {
			es := []Entry{}
			for _, e := range sh.Own {
				if e.Letter == letter {
					es = append(es, e)
				}
			}
			if len(es) == 0 {
				for _, e := range sh.Before {
					if e.Letter == letter {
						es = append(es, e)
					}
				}
			}
			return es
		}
		switch r.Verb {
		case "atleast":
			if n := int64(len(of(r.A))); n < r.N {
				f.miss(fmt.Sprintf("There are %d.", n))
			}
		case "has":
			for _, e := range of(r.A) {
				switch {
				case r.B == "text" && e.Body == "":
					f.miss(e.No() + " has no text.")
				case r.B == "effort" && e.Effort == 0:
					f.miss(e.No() + " has no effort.")
				case r.B == "result" && e.State == "":
					f.miss(e.No() + " has no result.")
				case r.B != "text" && r.B != "effort" && r.B != "result" && e.Lines == "":
					f.miss(e.No() + " has no " + r.B + ".")
				}
			}
		case "leads":
			hit := map[string]bool{}
			for _, e := range sh.Own {
				if e.Letter == r.B {
					for _, l := range e.Links {
						hit[l] = true
					}
				}
			}
			for _, e := range of(r.A) {
				if !hit[e.No()] {
					f.miss("No " + r.B + " refers to " + e.No() + " “" + short(e.Title) + "”.")
				}
			}
		case "comes":
			for _, e := range of(r.A) {
				if !slices.ContainsFunc(e.Links, func(l string) bool {
					m := noForm.FindStringSubmatch(l)
					return m != nil && m[1] == r.B
				}) {
					f.miss(e.No() + " refers to no " + r.B + ".")
				}
			}
		case "state":
			for _, e := range of(r.A) {
				if e.State != r.B {
					s := e.State
					if s == "" {
						s = "open"
					}
					f.miss(e.No() + " is " + s + ".")
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// refsIn returns the numbers of a line field that point to other entries of the same document.
func refsIn(kind, s string) []string {
	if kind == kTask {
		return numbers(s)
	}
	out := []string{}
	add := func(x string) {
		if x = strings.TrimSpace(x); noForm.MatchString(x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	for _, l := range lines(s) {
		head, _, _ := strings.Cut(l, ":")
		if kind == kFlow {
			a, b, _ := strings.Cut(head, ">")
			add(strings.TrimRight(a, "-= "))
			add(b)
			continue
		}
		add(head)
	}
	return out
}

// Circle returns a chain that leads back to its start, or nil.
func Circle(order []string, needs map[string][]string) []string {
	state := map[string]int{}
	type frame struct {
		no string
		i  int
	}
	for _, start := range order {
		if state[start] != 0 {
			continue
		}
		stack := []frame{{start, 0}}
		state[start] = 1
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			if f.i == len(needs[f.no]) {
				state[f.no] = 2
				stack = stack[:len(stack)-1]
				continue
			}
			n := needs[f.no][f.i]
			f.i++
			switch state[n] {
			case 0:
				state[n] = 1
				stack = append(stack, frame{n, 0})
			case 1:
				c := []string{}
				for _, x := range stack {
					if len(c) > 0 || x.no == n {
						c = append(c, x.no)
					}
				}
				return append(c, n)
			}
		}
	}
	return nil
}

// Faults returns the reasons why a procedure cannot be used.
func Faults(ss []Station) []string {
	out := []string{}
	bad := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	if len(ss) == 0 {
		return []string{"It has no seat yet."}
	}
	at := map[string]int{}
	names := map[string]bool{}
	for i, s := range ss {
		who := "Seat " + strconv.Itoa(i+1)
		if s.Name == "" || s.Doc == "" {
			bad("%s needs a name and the name of its document.", who)
		}
		if k := strings.ToLower(s.Doc); names[k] && k != "" {
			bad("Two documents are called “%s”.", s.Doc)
		} else {
			names[k] = true
		}
		if len(s.Holds) == 0 {
			bad("%s holds no entries. Give at least one letter and name.", who)
		}
		for _, h := range s.Holds {
			if !letterForm.MatchString(h.Letter) || h.Name == "" || kindOf(h.Kind).Key == "" {
				bad("%s has an entry without a letter (A to Z, one or two), a name or a kind.", who)
				continue
			}
			if j, taken := at[h.Letter]; taken {
				bad("The letter %s is used by seat %d and seat %d. Every letter belongs to one seat.", h.Letter, j+1, i+1)
				continue
			}
			at[h.Letter] = i
		}
	}
	order, needs := []string{}, map[string][]string{}
	for i, s := range ss {
		k := "“" + s.Doc + "”"
		order = append(order, k)
		for _, n := range s.Needs {
			if n < 0 || n >= len(ss) {
				bad("%s needs a document that does not exist.", k)
				continue
			}
			if n == i {
				bad("%s cannot need itself.", k)
				continue
			}
			needs[k] = append(needs[k], "“"+ss[n].Doc+"”")
		}
	}
	if c := Circle(order, needs); c != nil {
		bad("The documents need each other in a circle: %s. Nobody could begin.", strings.Join(c, " needs "))
	}
	for i, s := range ss {
		for _, t := range s.Checks {
			r := ReadRule(t)
			if r.Verb == "" {
				continue
			}
			mine := func(l string) bool { j, ok := at[l]; return ok && j == i }
			known := func(l string) bool { j, ok := at[l]; return ok && (j == i || slices.Contains(s.Needs, j)) }
			switch {
			case !known(r.A):
				bad("%s: “%s” speaks of %s, which is neither in this document nor in one it needs.", s.Doc, r.Text, r.A)
			case r.Verb == "leads" && !mine(r.B):
				bad("%s: “%s” has to end with an entry of this document.", s.Doc, r.Text)
			case r.Verb == "comes" && (!mine(r.A) || !known(r.B)):
				bad("%s: “%s” has to begin with an entry of this document and end with one it needs.", s.Doc, r.Text)
			}
		}
	}
	return out
}

// Step is one task with its calculated times, in hundredths of working days from the start.
type Step struct {
	No, Title    string
	ID           int64
	Effort       int64
	After        []string
	Early, Late  int64 // earliest and latest start
	Critical     bool
	State        string
	From, To     string // days, when the start is known
	Row          int
	EarlyE, Free int64 // earliest end, and the time it can slip
}

// Plan calculates the earliest and latest times of all tasks and the critical path.
func Plan(es []Entry) ([]Step, int64, []string) {
	by, order, needs := map[string]int{}, []string{}, map[string][]string{}
	ss := []Step{}
	for _, e := range es {
		by[e.No()] = len(ss)
		order = append(order, e.No())
		ss = append(ss, Step{No: e.No(), Title: e.Title, ID: e.ID, Effort: e.Effort, State: e.State})
	}
	for i, e := range es {
		for _, r := range refsIn(kTask, e.Lines) {
			if _, ok := by[r]; ok {
				ss[i].After = append(ss[i].After, r)
				needs[e.No()] = append(needs[e.No()], r)
			}
		}
	}
	if c := Circle(order, needs); c != nil {
		return ss, 0, c
	}
	wait, next, queue := map[string]int{}, map[string][]string{}, []string{}
	for _, no := range order {
		wait[no] = len(needs[no])
		for _, n := range needs[no] {
			next[n] = append(next[n], no)
		}
		if wait[no] == 0 {
			queue = append(queue, no)
		}
	}
	end, topo := int64(0), []string{}
	for len(queue) > 0 {
		no := queue[0]
		queue = queue[1:]
		topo = append(topo, no)
		s := &ss[by[no]]
		s.EarlyE = s.Early + s.Effort
		end = max(end, s.EarlyE)
		for _, n := range next[no] {
			t := &ss[by[n]]
			t.Early = max(t.Early, s.EarlyE)
			if wait[n]--; wait[n] == 0 {
				queue = append(queue, n)
			}
		}
	}
	for i := len(topo) - 1; i >= 0; i-- {
		s := &ss[by[topo[i]]]
		late := end
		for _, n := range next[s.No] {
			late = min(late, ss[by[n]].Late)
		}
		s.Late = late - s.Effort
		s.Free = s.Late - s.Early
		s.Critical = s.Free == 0 && s.Effort > 0
	}
	return ss, end, nil
}
