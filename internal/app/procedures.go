package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

func stationsOf(p Row) []Station {
	ss := []Station{}
	_ = json.Unmarshal([]byte(p.S("stations")), &ss)
	return ss
}

// modules adds the parts that need no pages of their own.
func (s *service) modules() error {
	a := s.a
	if err := a.AddResource(&platform.Resource{Key: "terms", Title: "Glossary", Singular: "word", Icon: "book", Order: "word",
		Desc: "What a word means in this workspace. A connected model gets these words with every request.",
		Fields: []platform.Field{
			{Name: "word", Label: "Word", Type: "text", Required: true, List: true},
			{Name: "meaning", Label: "Meaning", Type: "textarea", Required: true, List: true},
		},
		Check: func(_ *ctx, r Row) error {
			r["word"], r["meaning"] = line(r.S("word"), 120), clean(r.S("meaning"), 1000)
			if r.S("word") == "" || r.S("meaning") == "" {
				return userErr("Write the word and what it means.")
			}
			return nil
		}}); err != nil {
		return err
	}
	return a.AddResource(&platform.Resource{Key: "days_off", Title: "Days off", Singular: "day off", Icon: "clock", Order: "first_day DESC",
		Desc: "Days on which nobody works. Work plans leave them out, like weekends.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "first_day", Label: "First day", Type: "date", Required: true, List: true},
			{Name: "last_day", Label: "Last day", Type: "date", Required: true, List: true},
		},
		Check: func(_ *ctx, r Row) error {
			r["name"] = line(r.S("name"), 200)
			switch {
			case r.S("name") == "":
				return userErr("Give the days a name.")
			case !validDay(r.S("first_day")) || !validDay(r.S("last_day")):
				return userErr("Enter both days as dates.")
			case r.S("last_day") < r.S("first_day"):
				return userErr("The last day is before the first.")
			}
			return nil
		}})
}

func (s *service) procedureOf(c *ctx) (Row, error) {
	return s.a.Record("procedures", c.WSID(), c.ID("id"))
}

// reform changes the seats of a procedure, if nobody else has done so since the page was read.
func (s *service) reform(c *ctx, msg string, fn func([]Station) ([]Station, error)) error {
	p, err := s.procedureOf(c)
	if err != nil {
		return err
	}
	to := fmt.Sprintf("/app/procedures/%d", p.I("id"))
	if c.F("rev") != p.S("rev") {
		return c.Fail(to, "Somebody changed this procedure after you opened it. Look at it again.")
	}
	ss, err := fn(stationsOf(p))
	if err != nil {
		return s.back(c, to, "", err)
	}
	j, _ := json.Marshal(ss)
	n, err := s.a.DB.Changed("UPDATE procedures SET stations=?,rev=rev+1,updated_at=? WHERE id=? AND rev=?", string(j), s.now(), p.I("id"), p.I("rev"))
	if err != nil {
		return err
	}
	if n == 0 {
		return c.Fail(to, "Somebody changed this procedure at the same moment. Look at it again.")
	}
	return c.Go(to, msg)
}

const (
	mostSeats  = 20
	mostShapes = 6
	mostChecks = 30
)

// readStation reads the form of one seat.
func readStation(c *ctx, count, own int) (Station, error) {
	_ = c.F("name")
	x := Station{Name: line(c.F("name"), 100), Duty: clean(c.F("duty"), 2000), Doc: line(c.F("doc"), 100)}
	f := c.R.PostForm
	for i := range f["letter"] {
		if i >= mostShapes || i >= len(f["what"]) || i >= len(f["kind"]) {
			break
		}
		h := Shape{strings.ToUpper(line(f["letter"][i], 5)), line(f["what"][i], 60), f["kind"][i]}
		if h.Letter == "" && h.Name == "" {
			continue
		}
		if !letterForm.MatchString(h.Letter) {
			return x, userErr("The short sign of an entry is one or two letters from A to Z.")
		}
		if h.Name == "" || kindOf(h.Kind).Key == "" {
			return x, userErr("Give the entries with the letter " + h.Letter + " a name and a kind.")
		}
		x.Holds = append(x.Holds, h)
	}
	for _, n := range f["needs"] {
		if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < count && i != own && !slices.Contains(x.Needs, i) {
			x.Needs = append(x.Needs, i)
		}
	}
	for _, l := range lines(clean(c.F("checks"), 10000)) {
		if len(x.Checks) == mostChecks {
			return x, userErr(fmt.Sprintf("A checklist has at most %d lines.", mostChecks))
		}
		x.Checks = append(x.Checks, line(l, 300))
	}
	if x.Name == "" || x.Doc == "" {
		return x, userErr("Give the seat and its document a name.")
	}
	return x, nil
}

func (s *service) procedureRoutes() {
	a := s.a
	a.Member("GET /app/procedures", "viewer", func(c *ctx) error {
		ps, err := a.DB.All("SELECT * FROM procedures WHERE workspace_id=? ORDER BY id LIMIT 200", c.WSID())
		if err != nil {
			return err
		}
		for _, p := range ps {
			st := stationsOf(p)
			p["stations"], p["faults"] = st, len(Faults(st))
		}
		return c.Render("procedures", Row{"Title": "Procedures", "Rows": ps})
	})
	a.Member("POST /app/procedures", "editor", func(c *ctx) error {
		name := line(c.F("name"), 200)
		if name == "" {
			return userErr("Give the procedure a name.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM procedures WHERE workspace_id=?", c.WSID()) >= 200 {
			return userErr("A workspace has at most 200 procedures.")
		}
		body := "[]"
		if from := (Row{"n": c.F("from")}).I("n"); from > 0 {
			o, err := a.Record("procedures", c.WSID(), from)
			if err != nil {
				return err
			}
			body = o.S("stations")
		}
		id, err := a.DB.Insert("procedures", Row{"workspace_id": c.WSID(), "user_id": c.UID(), "name": name, "about": clean(c.F("about"), 2000), "stations": body, "created_at": s.now(), "updated_at": s.now()})
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/procedures/%d", id), "Now go through the seats one by one.")
	})
	a.Member("GET /app/procedures/{id}", "viewer", func(c *ctx) error {
		p, err := s.procedureOf(c)
		if err != nil {
			return err
		}
		ss := stationsOf(p)
		type seat struct {
			Station
			I     int
			Blank []int
			Rules []Rule
			Has   map[int]bool
			Text  string
		}
		rows := []seat{}
		for i, x := range ss {
			r := seat{Station: x, I: i, Has: map[int]bool{}, Text: strings.Join(x.Checks, "\n")}
			for j := len(x.Holds); j < min(mostShapes, max(4, len(x.Holds)+1)); j++ {
				r.Blank = append(r.Blank, j)
			}
			for _, n := range x.Needs {
				r.Has[n] = true
			}
			for _, t := range x.Checks {
				r.Rules = append(r.Rules, ReadRule(t))
			}
			rows = append(rows, r)
		}
		return c.Render("procedure", Row{"Title": p.S("name"), "Rec": p, "Rows": rows, "Faults": Faults(ss), "Kinds": Kinds, "Write": c.Can("editor"), "Blank": []int{0, 1, 2, 3}, "Full": len(ss) >= mostSeats})
	})
	a.Member("POST /app/procedures/{id}", "editor", func(c *ctx) error {
		p, err := s.procedureOf(c)
		if err != nil {
			return err
		}
		n := line(c.F("name"), 200)
		if n == "" {
			return userErr("Give the procedure a name.")
		}
		if _, err := a.DB.Run("UPDATE procedures SET name=?,about=?,updated_at=? WHERE id=?", n, clean(c.F("about"), 2000), s.now(), p.I("id")); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/procedures/%d", p.I("id")), "Saved.")
	})
	a.Member("POST /app/procedures/{id}/seat", "editor", func(c *ctx) error {
		return s.reform(c, "Saved. Projects that already run keep the procedure they began with.", func(ss []Station) ([]Station, error) {
			i, err := strconv.Atoi(c.F("at"))
			if err != nil || i < 0 || i > len(ss) {
				i = len(ss)
			}
			if i == len(ss) && i >= mostSeats {
				return nil, userErr(fmt.Sprintf("A procedure has at most %d seats.", mostSeats))
			}
			x, err := readStation(c, len(ss), i)
			if err != nil {
				return nil, err
			}
			if i == len(ss) {
				return append(ss, x), nil
			}
			ss[i] = x
			return ss, nil
		})
	})
	a.Member("POST /app/procedures/{id}/move", "editor", func(c *ctx) error {
		return s.reform(c, "", func(ss []Station) ([]Station, error) {
			i, _ := strconv.Atoi(c.F("at"))
			j := i - 1
			if c.F("to") == "down" {
				j = i + 1
			}
			if i < 0 || i >= len(ss) || j < 0 || j >= len(ss) {
				return ss, nil
			}
			ss[i], ss[j] = ss[j], ss[i]
			for k := range ss {
				for n, x := range ss[k].Needs {
					switch x {
					case i:
						ss[k].Needs[n] = j
					case j:
						ss[k].Needs[n] = i
					}
				}
			}
			return ss, nil
		})
	})
	a.Member("POST /app/procedures/{id}/drop", "editor", func(c *ctx) error {
		return s.reform(c, "The seat is gone.", func(ss []Station) ([]Station, error) {
			i, err := strconv.Atoi(c.F("at"))
			if err != nil || i < 0 || i >= len(ss) {
				return nil, userErr("There is no such seat.")
			}
			ss = slices.Delete(ss, i, i+1)
			for k := range ss {
				ns := []int{}
				for _, x := range ss[k].Needs {
					if x > i {
						ns = append(ns, x-1)
					} else if x < i {
						ns = append(ns, x)
					}
				}
				ss[k].Needs = ns
			}
			return ss, nil
		})
	})
	a.Member("POST /app/procedures/{id}/delete", "manager", func(c *ctx) error {
		p, err := s.procedureOf(c)
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("DELETE FROM procedures WHERE id=?", p.I("id")); err != nil {
			return err
		}
		return c.Go("/app/procedures", "Deleted. Projects that began with it keep their copy.")
	})
}

// starter gives a new workspace procedures to begin with.
func (s *service) starter(ws, owner int64) error {
	for _, p := range Ready() {
		j, err := json.Marshal(p.Stations)
		if err != nil {
			return err
		}
		if _, err := s.a.DB.Insert("procedures", Row{"workspace_id": ws, "user_id": owner, "name": p.Name, "about": p.About, "stations": string(j), "created_at": s.now(), "updated_at": s.now()}); err != nil {
			return err
		}
	}
	return nil
}

// Procedure is a chain of seats with a name.
type Procedure struct {
	Name, About string
	Stations    []Station
}

// Ready returns the procedures every workspace begins with.
func Ready() []Procedure {
	return []Procedure{
		{"Software feature", "From a need to release notes. Seven documents, each signed before the next one rests on it.", []Station{
			{"Client", "Says what is needed and why, in the words of the people who need it. Does not say how it is built.", "Need", []Shape{{"N", "Need", kText}, {"G", "Limit", kText}}, nil, []string{"At least 1 N", "Every N has text", "The people who asked for this have read it"}},
			{"Product manager", "Turns needs into requirements that can be tested. Leaves out what nobody asked for.", "Requirements", []Shape{{"R", "Requirement", kPoints}}, []int{0}, []string{"Every N leads to an R", "Every R comes from an N", "Every R has points", "What is left out on purpose is written down"}},
			{"Architect", "Decides which parts there are, what data they keep and how they talk to each other.", "Design", []Shape{{"C", "Component", kPart}, {"D", "Record", kRecord}, {"F", "Flow", kFlow}}, []int{0, 1}, []string{"Every R leads to a C", "Every C has text", "Every D has fields", "At least 1 F"}},
			{"Project manager", "Cuts the work into tasks somebody can finish in a few days, and puts them in order.", "Work plan", []Shape{{"T", "Task", kTask}}, []int{1, 2}, []string{"Every C leads to a T", "Every T has effort", "The people who do the work agree with the effort"}},
			{"Tester", "Writes down how every requirement will be checked, before it is built.", "Test plan", []Shape{{"Q", "Case", kCheck}}, []int{1}, []string{"Every R leads to a Q", "Every Q has lines"}},
			{"Engineer", "Builds what the plan says, and notes what turned out differently.", "Build log", []Shape{{"B", "Change", kText}}, []int{2, 3}, []string{"Every T is done", "Every T leads to a B", "Every B has text"}},
			{"Release manager", "Lets it go out when the cases have passed, and tells people what is new.", "Release notes", []Shape{{"V", "Note", kText}}, []int{1, 4, 5}, []string{"Every Q is passed", "Every R leads to a V", "Somebody outside the team understands the text"}},
		}},
		{"Public event", "From the occasion to the evening after. Works for an open day, a concert or a fair.", []Station{
			{"Host", "Says what the event is for, who should come and what it may cost.", "Occasion", []Shape{{"N", "Aim", kText}, {"G", "Limit", kText}}, nil, []string{"At least 1 N", "At least 1 G", "Every N has text"}},
			{"Programme lead", "Turns aims into items that people can visit.", "Programme", []Shape{{"P", "Item", kPoints}}, []int{0}, []string{"Every N leads to a P", "Every P has points"}},
			{"Site and safety", "Finds the dangers of every item and what is done about them.", "Safety plan", []Shape{{"S", "Measure", kPoints}}, []int{0, 1}, []string{"Every P leads to an S", "The fire service has seen the plan"}},
			{"Organiser", "Plans who does what until when.", "Schedule", []Shape{{"T", "Job", kTask}}, []int{1, 2}, []string{"Every P leads to a T", "Every S leads to a T", "Every T has effort"}},
			{"Reviewer", "Asks after the event what worked, item by item.", "Look back", []Shape{{"L", "Lesson", kText}}, []int{1, 3}, []string{"Every T is done", "Every P leads to an L"}},
		}},
		{"Answer to a tender", "From the call to an offer in which every demand has its answer.", []Station{
			{"Reader", "Takes every demand out of the call, with its page.", "Demands", []Shape{{"M", "Must", kText}, {"W", "Wish", kText}}, nil, []string{"At least 1 M", "Every M has text", "Somebody else has read the call as well"}},
			{"Specialist", "Answers every demand and names a proof.", "Answers", []Shape{{"A", "Answer", kPoints}}, []int{0}, []string{"Every M leads to an A", "Every A has points"}},
			{"Calculator", "Puts a price on every answer.", "Prices", []Shape{{"K", "Item", kText}}, []int{0, 1}, []string{"Every A leads to a K", "Every K has text", "The sum was checked by a second person"}},
			{"Signatory", "Decides whether the offer goes out, and under which reservations.", "Offer", []Shape{{"O", "Part", kText}}, []int{1, 2}, []string{"At least 1 O", "The closing date is met"}},
		}},
		{"New product", "From what customers do today to the first delivery.", []Station{
			{"Researcher", "Watches customers and writes down what they do, not what we wish.", "Observations", []Shape{{"N", "Observation", kText}}, nil, []string{"At least 3 N", "Every N has text"}},
			{"Product lead", "Promises something for every observation that matters.", "Promise", []Shape{{"R", "Promise", kPoints}}, []int{0}, []string{"Every R comes from an N", "Every R has points", "Observations without a promise were left out on purpose"}},
			{"Designer", "Draws the parts of the product and which part keeps which promise.", "Concept", []Shape{{"C", "Part", kPart}}, []int{1}, []string{"Every R leads to a C"}},
			{"Buyer", "Finds a source and a price for every part.", "Sources", []Shape{{"K", "Source", kText}}, []int{2}, []string{"Every C leads to a K", "Every K has text"}},
			{"Production", "Plans the way to the first delivery.", "Production plan", []Shape{{"T", "Step", kTask}}, []int{2, 3}, []string{"Every C leads to a T", "Every T has effort"}},
			{"Quality", "Checks the first piece against every promise.", "First piece", []Shape{{"Q", "Check", kCheck}}, []int{1, 4}, []string{"Every R leads to a Q", "Every Q has lines", "Every Q is passed"}},
		}},
	}
}
