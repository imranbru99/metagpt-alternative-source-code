package app

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

// Beginning is what a new project needs.
type Beginning struct {
	Title, Idea, Procedure, Start string
	Stations                      []Station
	Apart, Model                  bool
	First                         int64 // who takes the first seat
}

// create stores a project with a copy of the procedure, so that later changes of the procedure do not reach it.
func (s *service) create(ws, uid int64, plan platform.Row, b Beginning) (int64, error) {
	b.Title, b.Idea = line(b.Title, 200), clean(b.Idea, 8000)
	switch {
	case b.Title == "":
		return 0, userErr("Give the project a name.")
	case b.Idea == "":
		return 0, userErr("Write the idea in at least one sentence. The first document begins with it.")
	case b.Start != "" && !validDay(b.Start):
		return 0, userErr("The first working day is not a date.")
	}
	if f := Faults(b.Stations); len(f) > 0 {
		return 0, userErr("This procedure cannot be used yet. " + f[0])
	}
	t, err := s.a.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = t.Rollback() }()
	db := store{t}
	if err := s.room(db, plan, ws, 0); err != nil {
		return 0, err
	}
	yes := func(b bool) int64 {
		if b {
			return 1
		}
		return 0
	}
	p, err := db.Insert("projects", Row{"workspace_id": ws, "user_id": uid, "title": b.Title, "idea": b.Idea, "procedure": line(b.Procedure, 200), "start_on": b.Start, "apart": yes(b.Apart), "use_model": yes(b.Model), "created_at": s.now()})
	if err != nil {
		return 0, err
	}
	ids := []int64{}
	for i, x := range b.Stations {
		h, _ := json.Marshal(x.Holds)
		id, err := db.Insert("seats", Row{"project_id": p, "pos": i + 1, "name": x.Name, "duty": x.Duty, "doc": x.Doc, "holds": string(h), "checks": strings.Join(x.Checks, "\n"), "touched_at": s.now()})
		if err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	for i, x := range b.Stations {
		ns := []int64{}
		for _, n := range x.Needs {
			ns = append(ns, ids[n])
		}
		j, _ := json.Marshal(ns)
		if err := db.Run("UPDATE seats SET needs=? WHERE id=?", string(j), ids[i]); err != nil {
			return 0, err
		}
	}
	x := &act{store: db, s: s, uid: uid}
	if x.p, err = db.One("SELECT * FROM projects WHERE id=?", p); err != nil {
		return 0, err
	}
	if err := x.load(); err != nil {
		return 0, err
	}
	if err := x.log(0, "began the project", b.Procedure); err != nil {
		return 0, err
	}
	if b.First > 0 {
		for _, k := range x.seats {
			if len(k.Needs) == 0 {
				if err := x.place(k, b.First, "person"); err != nil {
					return 0, err
				}
				break
			}
		}
	}
	if err := x.settle(); err != nil {
		return 0, err
	}
	if err := t.Commit(); err != nil {
		return 0, err
	}
	for _, f := range x.after {
		f()
	}
	return p, nil
}

func (s *service) room(db reader, ws platform.Row, id, except int64) error {
	lim, ok := s.a.PlanOf(ws).Limits["projects"]
	if ok && lim >= 0 && db.Int("SELECT COUNT(*) FROM projects WHERE workspace_id=? AND status='active' AND id<>?", id, except) >= lim {
		return userErr(fmt.Sprintf("Your plan includes %d open projects. Close one or upgrade.", lim))
	}
	return nil
}

func (s *service) names(ws int64) map[int64]string {
	us, _ := s.a.DB.All("SELECT id,name FROM users WHERE id IN (SELECT user_id FROM members WHERE workspace_id=?1) OR id IN (SELECT user_id FROM projects WHERE workspace_id=?1) OR id IN (SELECT e.user_id FROM events e JOIN projects p ON p.id=e.project_id WHERE p.workspace_id=?1) OR id IN (SELECT r.user_id FROM remarks r JOIN projects p ON p.id=r.project_id WHERE p.workspace_id=?1) OR id IN (SELECT h.user_id FROM hours h JOIN projects p ON p.id=h.project_id WHERE p.workspace_id=?1)", ws)
	m := map[int64]string{}
	for _, u := range us {
		m[u.I("id")] = u.S("name")
	}
	return m
}

func (s *service) writers(ws int64) []Row {
	rs, _ := s.a.DB.All("SELECT u.id,u.name,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role<>'viewer' AND u.status='active' ORDER BY u.name", ws)
	return rs
}

func pageHref(id int64, tab string) string {
	if tab != "" {
		tab = "/" + tab
	}
	return fmt.Sprintf("/app/projects/%d%s", id, tab)
}

// page renders a page of one project.
func (s *service) page(c *ctx, name string, p Row, tab string, d Row) error {
	d["P"], d["Tab"], d["Leads"], d["Closed"], d["Ready"] = p, tab, leads(c, p), p.S("status") != "active", s.model(p.I("workspace_id")).Ready()
	if d["Title"] == nil {
		d["Title"] = p.S("title")
	}
	if d["Names"] == nil {
		d["Names"] = s.names(c.WSID())
	}
	return c.Render(name, d)
}

func (s *service) projectRoutes() {
	a := s.a
	id := func(c *ctx) int64 { return c.ID("id") }
	a.Member("GET /app/projects", "viewer", s.projects)
	a.Member("GET /app/projects/new", "editor", func(c *ctx) error {
		return s.newForm(c, Row{"procedure": c.F("procedure"), "model": "1", "mine": "1"}, 200, "")
	})
	a.Member("POST /app/projects", "editor", func(c *ctx) error {
		pr, err := a.DB.One("SELECT * FROM procedures WHERE id=? AND workspace_id=?", (Row{"n": c.F("procedure")}).I("n"), c.WSID())
		if err == nil && pr == nil {
			err = userErr("Choose a procedure.")
		}
		var p int64
		if err == nil {
			b := Beginning{Title: c.F("title"), Idea: c.F("idea"), Procedure: pr.S("name"), Start: c.F("start_on"), Stations: stationsOf(pr), Apart: c.F("apart") != "", Model: c.F("model") != ""}
			if c.F("mine") != "" {
				b.First = c.UID()
			}
			p, err = s.create(c.WSID(), c.UID(), c.WS, b)
		}
		if asUser(err) {
			return s.newForm(c, Row{"title": c.F("title"), "idea": c.F("idea"), "procedure": c.F("procedure"), "start_on": c.F("start_on"), "apart": c.F("apart"), "model": c.F("model"), "mine": c.F("mine")}, 422, err.Error())
		}
		if err != nil {
			return err
		}
		return c.Go(pageHref(p, ""), "The project has begun. Give the seats to people, or take them yourself.")
	})
	a.Member("GET /app/projects/export.csv", "viewer", func(c *ctx) error {
		ps, err := a.DB.All("SELECT p.*,u.name AS lead,(SELECT COUNT(*) FROM seats k WHERE k.project_id=p.id) AS docs,(SELECT COUNT(*) FROM seats k WHERE k.project_id=p.id AND k.status='signed') AS done,(SELECT COUNT(*) FROM doubts d WHERE d.project_id=p.id AND d.status='open') AS marks FROM projects p LEFT JOIN users u ON u.id=p.user_id WHERE p.workspace_id=? ORDER BY p.id", c.WSID())
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="projects.csv"`)
		w := csv.NewWriter(c.W)
		_ = w.Write([]string{"id", "title", "idea", "procedure", "status", "lead", "documents", "signed", "open_marks", "started", "closed", "verdict"})
		for _, p := range ps {
			end := ""
			if p.I("closed_at") > 0 {
				end = dayOf(p.I("closed_at"))
			}
			_ = w.Write(safeRow(p.S("id"), p.S("title"), p.S("idea"), p.S("procedure"), p.S("status"), p.S("lead"), p.S("docs"), p.S("done"), p.S("marks"), dayOf(p.I("created_at")), end, p.S("verdict")))
		}
		w.Flush()
		return w.Error()
	})
	a.Member("GET /app/projects/{id}", "viewer", s.project)
	a.Member("GET /app/projects/{id}/matrix", "viewer", s.matrixPage)
	a.Member("GET /app/projects/{id}/drawings", "viewer", s.drawingsPage)
	a.Member("GET /app/projects/{id}/costs", "viewer", s.costsPage)
	a.Member("GET /app/projects/{id}/history", "viewer", func(c *ctx) error {
		p, err := projectOf(a.DB, c, id(c))
		if err != nil {
			return err
		}
		pg := max(1, (Row{"n": c.F("page")}).I("n"))
		es, err := a.DB.All("SELECT e.*,k.doc FROM events e LEFT JOIN seats k ON k.id=e.seat_id WHERE e.project_id=? ORDER BY e.id DESC LIMIT 101 OFFSET ?", p.I("id"), (pg-1)*100)
		if err != nil {
			return err
		}
		more := len(es) > 100
		return s.page(c, "history", p, "history", Row{"Events": es[:min(100, len(es))], "Page": pg, "Prev": pg - 1, "Next": pg + 1, "More": more})
	})
	a.Member("GET /app/projects/{id}/seats", "viewer", func(c *ctx) error {
		p, err := projectOf(a.DB, c, id(c))
		if err != nil {
			return err
		}
		ss, err := seatsOf(a.DB, p.I("id"))
		if err != nil {
			return err
		}
		return s.page(c, "seats", p, "seats", Row{"Seats": ss, "People": s.writers(c.WSID()), "Price": hundredths(p.I("price")), "MaxCost": hundredths(p.I("max_cost") / 10000)})
	})
	a.Member("POST /app/seats/{id}/place", "editor", func(c *ctx) error {
		p := s.projectOfSeat(id(c))
		err := s.onSeat(c, id(c), func(x *act, k *Seat) error {
			if !leads(c, x.p) {
				return platform.ErrForbidden
			}
			if err := x.place(k, (Row{"n": c.F("holder")}).I("n"), c.F("sits")); err != nil {
				return err
			}
			mc, ok1 := amount(c.F("max_cost"))
			rate, ok2 := amount(c.F("rate"))
			hrs, ok3 := amount(c.F("max_hours"))
			if !ok1 || !ok2 || !ok3 {
				return userErr("Write amounts as numbers with at most two places behind the point.")
			}
			return x.set(k, false, Row{"max_requests": clamp((Row{"n": c.F("max_requests")}).I("n"), 0, 100000), "max_cost": mc * 10000, "rate": rate, "max_minutes": hrs * 60 / 100})
		})
		return s.back(c, fmt.Sprintf("%s#s%d", pageHref(p, "seats"), id(c)), "Saved.", err)
	})
	lead := func(c *ctx, to, msg string, fn func(*act) error) error {
		err := s.do(c, id(c), func(x *act) error {
			if !leads(c, x.p) {
				return platform.ErrForbidden
			}
			return fn(x)
		})
		return s.back(c, pageHref(id(c), to), msg, err)
	}
	a.Member("POST /app/projects/{id}/settings", "editor", func(c *ctx) error {
		return lead(c, "seats", "Saved.", func(x *act) error {
			if !x.active() {
				return isClosed
			}
			price, ok1 := amount(c.F("price"))
			mc, ok2 := amount(c.F("max_cost"))
			switch {
			case line(c.F("title"), 200) == "":
				return userErr("The project needs a name.")
			case clean(c.F("idea"), 8000) == "":
				return userErr("The project needs its idea.")
			case !ok1 || !ok2:
				return userErr("Write amounts as numbers with at most two places behind the point.")
			case c.F("start_on") != "" && !validDay(c.F("start_on")):
				return userErr("The first working day is not a date.")
			}
			apart, use := 0, 0
			if c.F("apart") != "" {
				apart = 1
				for _, k := range x.seats {
					if k.I("holder") > 0 {
						if n := x.neighbour(k, k.I("holder")); n != nil {
							return userErr(x.name(k.I("holder")) + " has the seats “" + k.S("name") + "” and “" + n.S("name") + "”, which are neighbours. Give one of them to somebody else first.")
						}
					}
				}
			}
			if c.F("use_model") != "" {
				use = 1
			}
			to := (Row{"n": c.F("lead")}).I("n")
			if to != x.p.I("user_id") {
				if !allowed(x, c.WSID(), to) {
					return userErr("Choose a lead who may write in this workspace.")
				}
				x.notify(to, "You now lead “"+short(x.p.S("title"))+"”", pageHref(x.pid(), ""))
				if err := x.log(0, "got a new lead", x.name(to)); err != nil {
					return err
				}
			}
			for k, v := range (Row{"use_model": use, "price": price, "user_id": to}) {
				x.p[k] = v
			}
			return x.Run("UPDATE projects SET title=?,idea=?,start_on=?,apart=?,use_model=?,price=?,max_cost=?,max_requests=?,user_id=?,rev=rev+1 WHERE id=?", line(c.F("title"), 200), clean(c.F("idea"), 8000), c.F("start_on"), apart, use, price, mc*10000, clamp((Row{"n": c.F("max_requests")}).I("n"), 0, 1000000), to, x.pid())
		})
	})
	a.Member("POST /app/projects/{id}/close", "editor", func(c *ctx) error {
		return lead(c, "", "The project is closed. Everything stays readable.", func(x *act) error {
			if !x.active() {
				return isClosed
			}
			why, how := clean(c.F("verdict"), 2000), "finished"
			if why == "" {
				return userErr("Write one sentence about how it ended.")
			}
			if c.F("how") == "stopped" {
				how = "stopped"
			} else {
				for _, k := range x.seats {
					if k.S("status") != signed {
						return userErr("“" + k.S("doc") + "” is not signed. Sign it, or give the project up and say why.")
					}
				}
				if n := x.Int("SELECT COUNT(*) FROM doubts WHERE project_id=? AND status='open'", x.pid()); n > 0 {
					return userErr(plural(n, "place") + " may still be out of date. Settle that first.")
				}
				if n := x.Int("SELECT COUNT(*) FROM remarks WHERE project_id=? AND kind='question' AND status='open'", x.pid()); n > 0 {
					return userErr(plural(n, "question") + " still open. Answer that first.")
				}
			}
			x.p["status"] = how
			if err := x.Run("UPDATE projects SET status=?,verdict=?,closed_at=?,rev=rev+1 WHERE id=?", how, why, s.now(), x.pid()); err != nil {
				return err
			}
			return x.log(0, map[string]string{"finished": "finished the project", "stopped": "gave the project up"}[how], why)
		})
	})
	a.Member("POST /app/projects/{id}/reopen", "editor", func(c *ctx) error {
		return lead(c, "", "The project is open again.", func(x *act) error {
			if x.active() {
				return userErr("This project is open.")
			}
			if err := s.room(x, c.WS, c.WSID(), x.pid()); err != nil {
				return err
			}
			x.p["status"] = "active"
			if err := x.Run("UPDATE projects SET status='active',closed_at=0,rev=rev+1 WHERE id=?", x.pid()); err != nil {
				return err
			}
			return x.log(0, "opened the project again", "")
		})
	})
	a.Member("POST /app/projects/{id}/delete", "editor", func(c *ctx) error {
		p, err := projectOf(a.DB, c, id(c))
		if err != nil {
			return err
		}
		if !leads(c, p) {
			return platform.ErrForbidden
		}
		n, err := a.DB.Changed("DELETE FROM projects WHERE id=? AND status<>'active'", p.I("id"))
		if err != nil {
			return err
		}
		if n == 0 {
			return userErr("Close the project before you delete it.")
		}
		c.Audit("project.delete", p.S("id"))
		return c.Go("/app/projects", "Deleted with all its documents and versions.")
	})
}

func (s *service) newForm(c *ctx, v Row, code int, bad string) error {
	ps, err := s.a.DB.All("SELECT * FROM procedures WHERE workspace_id=? ORDER BY id", c.WSID())
	if err != nil {
		return err
	}
	for _, p := range ps {
		st := stationsOf(p)
		p["stations"], p["fault"] = st, len(Faults(st)) > 0
	}
	if v.S("procedure") == "" {
		for _, p := range ps {
			if !p.B("fault") {
				v["procedure"] = p.S("id")
				break
			}
		}
	}
	if code != 200 {
		c.W.WriteHeader(code)
	}
	return c.Render("newproject", Row{"Title": "New project", "V": v, "Procedures": ps, "Bad": bad, "Ready": s.model(c.WSID()).Ready()})
}

// Stitch is one seat in the chain that is drawn for a project.
type Stitch struct {
	Pos                 int64
	Name, Doc, Who      string
	Status, Href        string
	Doubts, Asks, Drafs int64
}

func chainOf(ss []*Seat, names map[int64]string, marks, asks, drafts map[int64]int64) []Stitch {
	out := []Stitch{}
	for _, k := range ss {
		w := names[k.I("holder")]
		if k.S("sits") == "model" {
			w = "the model"
		}
		id := k.I("id")
		out = append(out, Stitch{k.I("pos"), k.S("name"), k.S("doc"), w, stateOf(k), seatHref(id), marks[id], asks[id], drafts[id]})
	}
	return out
}

// stateOf says how a document stands, for people.
func stateOf(k *Seat) string {
	switch {
	case k.S("status") == writing && k.B("returned"):
		return "returned"
	case k.S("status") == writing && k.I("version") > 0:
		return "changing"
	}
	return k.S("status")
}

func (s *service) counts(q string, args ...any) map[int64]int64 {
	rs, _ := s.a.DB.All(q, args...)
	m := map[int64]int64{}
	for _, r := range rs {
		m[r.I("id")] = r.I("n")
	}
	return m
}

func (s *service) signs(project int64) (marks, asks, drafts map[int64]int64) {
	return s.counts("SELECT seat_id AS id,COUNT(*) AS n FROM doubts WHERE project_id=? AND status='open' GROUP BY seat_id", project),
		s.counts("SELECT seat_id AS id,COUNT(*) AS n FROM remarks WHERE project_id=? AND kind='question' AND status='open' GROUP BY seat_id", project),
		s.counts("SELECT seat_id AS id,COUNT(*) AS n FROM drafts WHERE project_id=? AND status='waiting' GROUP BY seat_id", project)
}

func (s *service) projects(c *ctx) error {
	cond, show := "status='active'", c.F("show")
	if show != "" {
		cond, show = "status<>'active'", "closed"
	}
	pg := max(1, (Row{"n": c.F("page")}).I("n"))
	ps, err := s.a.DB.All("SELECT * FROM projects WHERE workspace_id=? AND "+cond+" ORDER BY id DESC LIMIT 31 OFFSET ?", c.WSID(), (pg-1)*30)
	if err != nil {
		return err
	}
	more := len(ps) > 30
	ps = ps[:min(30, len(ps))]
	names := s.names(c.WSID())
	for _, p := range ps {
		ss, err := seatsOf(s.a.DB, p.I("id"))
		if err != nil {
			return err
		}
		m, q, d := s.signs(p.I("id"))
		p["chain"] = chainOf(ss, names, m, q, d)
	}
	return c.Render("projects", Row{"Title": "Projects", "Rows": ps, "Show": show, "Names": names, "Page": pg, "Prev": pg - 1, "Next": pg + 1, "More": more})
}

// follow finds everything that rests on the given numbers, step by step. The first ring is not in the result.
func follow(es []Entry, start map[string]bool) map[string]bool {
	next := map[string][]string{}
	for _, e := range es {
		for _, l := range e.Links {
			next[l] = append(next[l], e.No())
		}
	}
	seen, queue := map[string]bool{}, []string{}
	for k := range start {
		queue = append(queue, k)
	}
	for len(queue) > 0 {
		no := queue[0]
		queue = queue[1:]
		for _, n := range next[no] {
			if !seen[n] && !start[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return seen
}

func (s *service) project(c *ctx) error {
	p, err := projectOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	pid := p.I("id")
	ss, err := seatsOf(s.a.DB, pid)
	if err != nil {
		return err
	}
	names := s.names(c.WSID())
	m, q, d := s.signs(pid)
	ds, err := s.a.DB.All("SELECT d.*,e.letter||e.n AS here,e.title,k.doc,f.doc AS cause_doc FROM doubts d JOIN seats k ON k.id=d.seat_id JOIN seats f ON f.id=d.cause_seat LEFT JOIN entries e ON e.id=d.entry_id WHERE d.project_id=? AND d.status='open' ORDER BY k.pos,d.id LIMIT 40", pid)
	if err != nil {
		return err
	}
	all, err := entriesOf(s.a.DB, pid, 0)
	if err != nil {
		return err
	}
	start := map[string]bool{}
	es, err := s.a.DB.All("SELECT DISTINCT e.letter||e.n AS no FROM doubts d JOIN entries e ON e.id=d.entry_id WHERE d.project_id=? AND d.status='open'", pid)
	if err != nil {
		return err
	}
	for _, e := range es {
		start[e.S("no")] = true
	}
	may := follow(all, start)
	type later struct {
		Doc, Href string
		Nos       []string
		More      int
	}
	rows, per := []Row{}, []later{}
	counts, efforts := map[int64]int{}, int64(0)
	for _, e := range all {
		counts[e.Row.I("seat_id")]++
	}
	for _, k := range ss {
		l := later{Doc: k.S("doc"), Href: seatHref(k.I("id"))}
		for _, e := range all {
			if e.Row.I("seat_id") == k.I("id") && may[e.No()] {
				if len(l.Nos) < 12 {
					l.Nos = append(l.Nos, e.No())
				} else {
					l.More++
				}
			}
		}
		if len(l.Nos) > 0 {
			per = append(per, l)
		}
		needs := []string{}
		for _, n := range k.Needs {
			if q := byID(ss, n); q != nil {
				needs = append(needs, q.S("doc"))
			}
		}
		if len(k.Holds) > 0 {
			for _, h := range k.Holds {
				if h.Kind == kTask {
					es := []Entry{}
					for _, e := range all {
						if e.Letter == h.Letter {
							es = append(es, e)
						}
					}
					_, end, _ := Plan(es)
					efforts = max(efforts, end)
				}
			}
		}
		rows = append(rows, Row{"K": k, "Needs": strings.Join(needs, ", "), "Count": counts[k.I("id")], "State": stateOf(k)})
	}
	asks, err := s.a.DB.All("SELECT r.*,e.letter||e.n AS here,k.doc FROM remarks r JOIN seats k ON k.id=r.seat_id LEFT JOIN entries e ON e.id=r.entry_id WHERE r.project_id=? AND r.kind='question' AND r.status='open' ORDER BY r.id LIMIT 20", pid)
	if err != nil {
		return err
	}
	ev, err := s.a.DB.All("SELECT e.*,k.doc FROM events e LEFT JOIN seats k ON k.id=e.seat_id WHERE e.project_id=? ORDER BY e.id DESC LIMIT 8", pid)
	if err != nil {
		return err
	}
	n := int64(0)
	for _, x := range m {
		n += x
	}
	return s.page(c, "project", p, "", Row{"Chain": chainOf(ss, names, m, q, d), "Rows": rows, "Names": names, "Doubts": ds, "DoubtCount": n, "May": per, "Asks": asks, "Events": ev, "Long": efforts, "Days": hundredths(efforts)})
}

// Cell is one field of the matrix.
type Cell struct {
	Nos  []Mark
	More int
	Gap  bool
}

// Mark is a number in the matrix.
type Mark struct {
	No, State string
	ID        int64
	Doubt     bool
}

// Line is one row of the matrix.
type Line struct {
	E     Entry
	Cells []Cell
}

// Matrix shows what each entry of one letter leads to in all later documents, however many steps away.
func Matrix(ss []*Seat, es []Entry, letter string, doubt map[int64]bool) (cols []Shape, rows []Line, gaps int) {
	at, begun := map[string]*Seat{}, map[string]bool{}
	for _, k := range ss {
		for _, h := range k.Holds {
			at[h.Letter] = k
		}
	}
	from := at[letter]
	if from == nil {
		return nil, nil, 0
	}
	below := map[int64]bool{from.I("id"): true}
	for range ss {
		for _, k := range ss {
			if !below[k.I("id")] && slices.ContainsFunc(k.Needs, func(n int64) bool { return below[n] }) {
				below[k.I("id")] = true
			}
		}
	}
	by, next := map[string]Entry{}, map[string][]string{}
	links := map[string]map[string]bool{}
	for _, e := range es {
		by[e.No()] = e
		begun[e.Letter] = true
		for _, l := range e.Links {
			next[l] = append(next[l], e.No())
			if m := noForm.FindStringSubmatch(l); m != nil {
				if links[e.Letter] == nil {
					links[e.Letter] = map[string]bool{}
				}
				links[e.Letter][m[1]] = true
			}
		}
	}
	for _, k := range ss {
		if k == from || !below[k.I("id")] {
			continue
		}
		cols = append(cols, k.Holds...)
	}
	// a sort of entries that never refers back is not a gap in every line
	used := map[string]bool{}
	for _, e := range es {
		if e.Letter != letter {
			continue
		}
		seen, queue := map[string]bool{e.No(): true}, []string{e.No()}
		hit := map[string][]string{}
		for len(queue) > 0 {
			no := queue[0]
			queue = queue[1:]
			for _, n := range next[no] {
				if !seen[n] {
					seen[n] = true
					hit[by[n].Letter] = append(hit[by[n].Letter], n)
					used[by[n].Letter] = true
					queue = append(queue, n)
				}
			}
		}
		l := Line{E: e}
		for _, h := range cols {
			c := Cell{}
			ns := hit[h.Letter]
			slices.SortFunc(ns, compareNo)
			for i, n := range ns {
				if i == 8 {
					c.More = len(ns) - 8
					break
				}
				x := by[n]
				c.Nos = append(c.Nos, Mark{n, x.State, x.ID, doubt[x.ID]})
			}
			l.Cells = append(l.Cells, c)
		}
		rows = append(rows, l)
	}
	for i := range rows {
		for j, h := range cols {
			if len(rows[i].Cells[j].Nos) == 0 && begun[h.Letter] && used[h.Letter] {
				rows[i].Cells[j].Gap = true
				gaps++
			}
		}
	}
	return cols, rows, gaps
}

// matrixOf loads a project for its matrix. want is the letter of the lines; empty takes the first with a later document.
func (s *service) matrixOf(p Row, want string) (letters []Shape, letter string, cols []Shape, rows []Line, gaps int, err error) {
	ss, err := seatsOf(s.a.DB, p.I("id"))
	if err != nil {
		return
	}
	es, err := entriesOf(s.a.DB, p.I("id"), 0)
	if err != nil {
		return
	}
	ds, err := s.a.DB.All("SELECT entry_id FROM doubts WHERE project_id=? AND status='open'", p.I("id"))
	if err != nil {
		return
	}
	doubt := map[int64]bool{}
	for _, d := range ds {
		doubt[d.I("entry_id")] = true
	}
	refs := map[string]bool{}
	for _, e := range es {
		for _, l := range e.Links {
			if m := noForm.FindStringSubmatch(l); m != nil {
				refs[m[1]] = true
			}
		}
	}
	for _, k := range ss {
		for _, h := range k.Holds {
			if refs[h.Letter] {
				letters = append(letters, h)
			}
		}
	}
	for _, h := range letters {
		if h.Letter == want {
			letter = want
		}
	}
	if letter == "" && len(letters) > 0 {
		letter = letters[0].Letter
		for _, h := range letters {
			if h.Kind == kPoints {
				letter = h.Letter
				break
			}
		}
	}
	cols, rows, gaps = Matrix(ss, es, letter, doubt)
	return
}

func (s *service) matrixPage(c *ctx) error {
	p, err := projectOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	ls, l, cols, rows, gaps, err := s.matrixOf(p, c.F("of"))
	if err != nil {
		return err
	}
	only := c.F("gaps") != ""
	if only {
		rows = slices.DeleteFunc(rows, func(r Line) bool { return !slices.ContainsFunc(r.Cells, func(c Cell) bool { return c.Gap }) })
	}
	pg, n := max(1, (Row{"n": c.F("page")}).I("n")), int64(len(rows))
	lo, hi := min(n, (pg-1)*100), min(n, pg*100)
	return s.page(c, "matrix", p, "matrix", Row{"Letters": ls, "Letter": l, "Cols": cols, "Rows": rows[lo:hi], "Gaps": gaps, "Only": only, "Page": pg, "Prev": pg - 1, "Next": pg + 1, "More": hi < n, "Total": n})
}

// Drawing is a picture the program makes out of the entries.
type Drawing struct {
	Key, Name, Doc, Note string
	SVG                  template.HTML
}

// workdays lists the names of n working days from the start on, without weekends and the days off of the workspace.
func (s *service) workdays(ws int64, start string, n int) []string {
	t, err := time.Parse(dayForm, start)
	if err != nil {
		return nil
	}
	off, _ := s.a.DB.All("SELECT first_day,last_day FROM days_off WHERE workspace_id=?", ws)
	out := []string{}
	for i := 0; len(out) < min(n, 3000) && i < 9000; i++ {
		d := t.AddDate(0, 0, i)
		k := d.Format(dayForm)
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || slices.ContainsFunc(off, func(o Row) bool { return o.S("first_day") <= k && k <= o.S("last_day") }) {
			continue
		}
		out = append(out, k)
	}
	return out
}

func (s *service) drawings(p Row) ([]Drawing, error) {
	ss, err := seatsOf(s.a.DB, p.I("id"))
	if err != nil {
		return nil, err
	}
	all, err := entriesOf(s.a.DB, p.I("id"), 0)
	if err != nil {
		return nil, err
	}
	out := []Drawing{}
	for _, k := range ss {
		of, own := map[string][]Entry{}, []Entry{}
		for _, e := range all {
			if e.Row.I("seat_id") == k.I("id") {
				kind := k.shape(e.Letter).Kind
				of[kind] = append(of[kind], e)
				own = append(own, e)
			}
		}
		put := func(key, name, svg string, n int) {
			if svg == "" {
				return
			}
			d := Drawing{Key: fmt.Sprintf("%d-%s", k.I("pos"), key), Name: name, Doc: k.S("doc"), SVG: template.HTML(svg)}
			if n > mostDrawn {
				d.Note = fmt.Sprintf("%d of %d are drawn.", mostDrawn, n)
			}
			out = append(out, d)
		}
		if es := of[kPart]; len(es) > 0 {
			put("parts", "Parts and what they use", DrawParts(es), len(es))
		}
		for i, f := range of[kFlow] {
			if i == 20 {
				break
			}
			parts := of[kPart]
			if len(parts) == 0 {
				parts = own
			}
			put("flow-"+strings.ToLower(f.No()), f.No()+" "+f.Title, DrawFlow(f, parts), 0)
		}
		if es := of[kRecord]; len(es) > 0 {
			put("data", "Data model", DrawRecords(es), len(es))
		}
		if es := of[kTask]; len(es) > 0 {
			st, end, _ := Plan(es)
			days := []string{}
			for _, d := range s.workdays(p.I("workspace_id"), p.S("start_on"), int(end/100)+1) {
				t, _ := time.Parse(dayForm, d)
				days = append(days, t.Format("2 Jan"))
			}
			put("plan", "Work plan with critical path", DrawPlan(st, end, days), len(es))
		}
	}
	return out, nil
}

func (s *service) drawingsPage(c *ctx) error {
	p, err := projectOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	ds, err := s.drawings(p)
	if err != nil {
		return err
	}
	return s.page(c, "drawings", p, "drawings", Row{"Drawings": ds})
}

func cents(n int64) string { return fmt.Sprintf("$%d.%02d", n/10000/100, n/10000%100) }

// millionths writes a cost so that small amounts do not look like nothing.
func millionths(n int64) string {
	if n > 0 && n < 10000 {
		return "under $0.01"
	}
	return cents(n)
}

func (s *service) costs(p Row) ([]Row, Row, error) {
	ss, err := seatsOf(s.a.DB, p.I("id"))
	if err != nil {
		return nil, nil, err
	}
	hs := s.counts("SELECT seat_id AS id,SUM(minutes) AS n FROM hours WHERE project_id=? GROUP BY seat_id", p.I("id"))
	out, tm, tw, tr := []Row{}, int64(0), int64(0), int64(0)
	for _, k := range ss {
		m := hs[k.I("id")]
		w := m * k.I("rate") / 60
		tm, tw, tr = tm+m, tw+w, tr+k.I("spent")
		pct, over := int64(0), false
		if k.I("max_minutes") > 0 {
			pct, over = min(100, m*100/k.I("max_minutes")), m > k.I("max_minutes")
		}
		ceiling := ""
		if k.I("max_cost") > 0 {
			ceiling = cents(k.I("max_cost"))
		}
		out = append(out, Row{"K": k, "Hours": hundredths(m * 100 / 60), "Planned": hundredths(k.I("max_minutes") * 100 / 60), "Pct": pct, "Over": over, "Work": platform.Money(w), "Model": millionths(k.I("spent")), "Ceiling": ceiling})
	}
	all := Row{"Hours": hundredths(tm * 100 / 60), "Work": platform.Money(tw), "Model": millionths(tr), "Sum": platform.Money(tw + tr/10000)}
	if p.I("max_cost") > 0 {
		all["Ceiling"] = cents(p.I("max_cost"))
	}
	return out, all, nil
}

func (s *service) costsPage(c *ctx) error {
	p, err := projectOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	rows, all, err := s.costs(p)
	if err != nil {
		return err
	}
	hs, err := s.a.DB.All("SELECT h.*,k.name FROM hours h JOIN seats k ON k.id=h.seat_id WHERE h.project_id=? ORDER BY h.day DESC,h.id DESC LIMIT 100", p.I("id"))
	if err != nil {
		return err
	}
	for _, h := range hs {
		h["hours"], h["when"] = hundredths(h.I("minutes")*100/60), sayDay(h.S("day"))
		h["mine"] = h.I("user_id") == c.UID() || leads(c, p)
	}
	js, err := s.a.DB.All("SELECT j.*,k.name FROM jobs j JOIN seats k ON k.id=j.seat_id WHERE j.project_id=? ORDER BY j.id DESC LIMIT 100", p.I("id"))
	if err != nil {
		return err
	}
	for _, j := range js {
		j["price"] = millionths(j.I("cost"))
	}
	mine := []*Seat{}
	ss, _ := seatsOf(s.a.DB, p.I("id"))
	for _, k := range ss {
		if sits(c, p, k) || leads(c, p) {
			mine = append(mine, k)
		}
	}
	return s.page(c, "costs", p, "costs", Row{"Rows": rows, "All": all, "Hours": hs, "Jobs": js, "Mine": mine, "Today": dayOf(s.now())})
}

// mine is the first page: what waits for this person, in all projects.
func (s *service) mine(c *ctx) (string, Row, error) {
	db, ws, me := s.a.DB, c.WSID(), c.UID()
	seats, err := db.All("SELECT k.*,p.title,p.user_id AS lead FROM seats k JOIN projects p ON p.id=k.project_id WHERE p.workspace_id=? AND p.status='active' AND (k.holder=? OR k.sits='model' AND p.user_id=?) ORDER BY p.id DESC,k.pos LIMIT 300", ws, me, me)
	if err != nil {
		return "", nil, err
	}
	d := s.counts("SELECT d.seat_id AS id,COUNT(*) AS n FROM doubts d JOIN projects p ON p.id=d.project_id WHERE p.workspace_id=? AND d.status='open' GROUP BY d.seat_id", ws)
	q := s.counts("SELECT r.seat_id AS id,COUNT(*) AS n FROM remarks r JOIN projects p ON p.id=r.project_id WHERE p.workspace_id=? AND r.kind='question' AND r.status='open' GROUP BY r.seat_id", ws)
	f := s.counts("SELECT r.seat_id AS id,COUNT(*) AS n FROM drafts r JOIN projects p ON p.id=r.project_id WHERE p.workspace_id=? AND r.status='waiting' GROUP BY r.seat_id", ws)
	now, wait, done := []Row{}, []Row{}, []Row{}
	for _, r := range seats {
		k := seatOf(r)
		id := k.I("id")
		say := []string{}
		if n := q[id]; n > 0 {
			say = append(say, plural(n, "question")+" to answer")
		}
		if n := d[id]; n > 0 {
			say = append(say, plural(n, "place")+" that may be out of date")
		}
		if n := f[id]; n > 0 {
			say = append(say, "a draft of the model to read")
		}
		r["say"], r["state"] = strings.Join(say, ", "), stateOf(k)
		switch {
		case k.S("status") == waiting:
			wait = append(wait, r)
		case k.S("status") == signed && len(say) == 0:
			done = append(done, r)
		default:
			now = append(now, r)
		}
	}
	free, err := db.All("SELECT k.*,p.title FROM seats k JOIN projects p ON p.id=k.project_id WHERE p.workspace_id=? AND p.status='active' AND k.holder=0 AND k.sits<>'model' ORDER BY k.status='waiting',p.id DESC,k.pos LIMIT 12", ws)
	if err != nil {
		return "", nil, err
	}
	asked, err := db.All("SELECT r.*,k.doc,p.title FROM remarks r JOIN seats k ON k.id=r.seat_id JOIN projects p ON p.id=r.project_id WHERE p.workspace_id=? AND p.status='active' AND r.user_id=? AND r.kind='question' ORDER BY r.status='open' DESC,r.id DESC LIMIT 6", ws, me)
	if err != nil {
		return "", nil, err
	}
	ps, err := db.All("SELECT * FROM projects WHERE workspace_id=? AND status='active' ORDER BY id DESC LIMIT 6", ws)
	if err != nil {
		return "", nil, err
	}
	names := s.names(ws)
	for _, p := range ps {
		ss, err := seatsOf(db, p.I("id"))
		if err != nil {
			return "", nil, err
		}
		m, a, r := s.signs(p.I("id"))
		p["chain"] = chainOf(ss, names, m, a, r)
	}
	return "desk", Row{"Title": "My desk", "Now": now, "Wait": wait, "Done": done, "Free": free, "Asked": asked, "Projects": ps, "Any": db.Int("SELECT COUNT(*) FROM projects WHERE workspace_id=?", ws), "Names": names}, nil
}
