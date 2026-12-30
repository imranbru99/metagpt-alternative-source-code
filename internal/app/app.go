// Package app contains the product modules.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/agent"
	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func userErr(s string) error { return platform.UserError(s) }

const schema = `
CREATE TABLE IF NOT EXISTS procedures(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', stations TEXT NOT NULL, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_procedures ON procedures(workspace_id);
CREATE TABLE IF NOT EXISTS projects(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, title TEXT NOT NULL, idea TEXT NOT NULL, procedure TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'active', verdict TEXT NOT NULL DEFAULT '', start_on TEXT NOT NULL DEFAULT '', apart INTEGER NOT NULL DEFAULT 0, use_model INTEGER NOT NULL DEFAULT 1, price INTEGER NOT NULL DEFAULT 0,
 max_requests INTEGER NOT NULL DEFAULT 60, used_requests INTEGER NOT NULL DEFAULT 0, max_cost INTEGER NOT NULL DEFAULT 0, spent INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, closed_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_projects ON projects(workspace_id,status);
CREATE TABLE IF NOT EXISTS seats(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, pos INTEGER NOT NULL, name TEXT NOT NULL, duty TEXT NOT NULL, doc TEXT NOT NULL, holds TEXT NOT NULL, needs TEXT NOT NULL DEFAULT '[]', checks TEXT NOT NULL DEFAULT '',
 sits TEXT NOT NULL DEFAULT 'person', holder INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'waiting', returned INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 0, intro TEXT NOT NULL DEFAULT '', rev INTEGER NOT NULL DEFAULT 1,
 max_requests INTEGER NOT NULL DEFAULT 20, used_requests INTEGER NOT NULL DEFAULT 0, max_cost INTEGER NOT NULL DEFAULT 0, spent INTEGER NOT NULL DEFAULT 0, max_minutes INTEGER NOT NULL DEFAULT 0, rate INTEGER NOT NULL DEFAULT 0, asked INTEGER NOT NULL DEFAULT 0, touched_at INTEGER NOT NULL DEFAULT 0, UNIQUE(project_id,pos));
CREATE INDEX IF NOT EXISTS ix_seats_holder ON seats(holder);
CREATE TABLE IF NOT EXISTS counters(project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, letter TEXT NOT NULL, n INTEGER NOT NULL, PRIMARY KEY(project_id,letter));
CREATE TABLE IF NOT EXISTS entries(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, letter TEXT NOT NULL, n INTEGER NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', lines TEXT NOT NULL DEFAULT '', effort INTEGER NOT NULL DEFAULT 0,
 origin TEXT NOT NULL DEFAULT 'person', user_id INTEGER NOT NULL DEFAULT 0, live INTEGER NOT NULL DEFAULT 1, place INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL DEFAULT '', state_by INTEGER NOT NULL DEFAULT 0, state_note TEXT NOT NULL DEFAULT '', state_at INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, touched_at INTEGER NOT NULL, UNIQUE(project_id,letter,n));
CREATE INDEX IF NOT EXISTS ix_entries ON entries(seat_id,live,place);
CREATE TABLE IF NOT EXISTS links(entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE, target TEXT NOT NULL, PRIMARY KEY(entry_id,target));
CREATE TABLE IF NOT EXISTS versions(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, n INTEGER NOT NULL, body TEXT NOT NULL, hash TEXT NOT NULL, user_id INTEGER NOT NULL, signer TEXT NOT NULL, confirmed TEXT NOT NULL DEFAULT '[]', rests TEXT NOT NULL DEFAULT '{}', note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, UNIQUE(seat_id,n));
CREATE TABLE IF NOT EXISTS bases(seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, need_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, version INTEGER NOT NULL, PRIMARY KEY(seat_id,need_id));
CREATE INDEX IF NOT EXISTS ix_bases ON bases(need_id);
CREATE TABLE IF NOT EXISTS doubts(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, entry_id INTEGER NOT NULL DEFAULT 0, cause TEXT NOT NULL, cause_seat INTEGER NOT NULL, from_v INTEGER NOT NULL, to_v INTEGER NOT NULL, what TEXT NOT NULL, was TEXT NOT NULL, now TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'open', user_id INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, closed_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_doubts ON doubts(seat_id,entry_id,cause) WHERE status='open';
CREATE INDEX IF NOT EXISTS ix_doubts ON doubts(project_id,status);
CREATE TABLE IF NOT EXISTS remarks(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, entry_id INTEGER NOT NULL DEFAULT 0, asked_from INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL, by_model INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL DEFAULT '', answer TEXT NOT NULL DEFAULT '', answer_by INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, answered_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_remarks ON remarks(seat_id,kind,status);
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, user_id INTEGER NOT NULL DEFAULT 0, wish TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'waiting', cost INTEGER NOT NULL DEFAULT 0, tokens INTEGER NOT NULL DEFAULT 0, guessed INTEGER NOT NULL DEFAULT 0, say TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, started_at INTEGER NOT NULL DEFAULT 0, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_jobs_live ON jobs(seat_id) WHERE status IN ('waiting','running');
CREATE INDEX IF NOT EXISTS ix_jobs ON jobs(status);
CREATE INDEX IF NOT EXISTS ix_jobs_project ON jobs(project_id,id);
CREATE TABLE IF NOT EXISTS drafts(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, job_id INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'waiting', note TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_drafts ON drafts(seat_id,status);
CREATE TABLE IF NOT EXISTS hours(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, minutes INTEGER NOT NULL, day TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_hours ON hours(seat_id);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, what TEXT NOT NULL, text TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_events ON events(project_id,id);
`

// The states of a document.
const (
	waiting = "waiting" // an earlier document is not signed
	ready   = "ready"   // can be taken over
	writing = "writing"
	signed  = "signed"
)

type service struct {
	a    *platform.App
	bg   context.Context
	wake chan struct{}
	now  func() int64
	// every is the pause between two looks at the list of requests.
	every time.Duration
}

func newService(bg context.Context, a *platform.App) *service {
	return &service{a: a, bg: bg, wake: make(chan struct{}, 1), now: platform.Now, every: 2 * time.Second}
}
func (s *service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// reader is a database or a transaction.
type reader interface {
	All(q string, args ...any) ([]Row, error)
	One(q string, args ...any) (Row, error)
	Int(q string, args ...any) int64
}

// store offers the helpers of the database inside a transaction.
type store struct{ tx *sql.Tx }

func (s store) All(q string, args ...any) ([]Row, error) {
	rows, err := s.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				r[c] = string(b)
			} else {
				r[c] = vals[i]
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s store) One(q string, args ...any) (Row, error) {
	rs, err := s.All(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (s store) Int(q string, args ...any) int64 {
	var n sql.NullInt64
	if s.tx.QueryRow(q, args...).Scan(&n) != nil {
		return 0
	}
	return n.Int64
}

func (s store) Run(q string, args ...any) error { _, err := s.tx.Exec(q, args...); return err }

func (s store) Changed(q string, args ...any) (int64, error) {
	r, err := s.tx.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (s store) Insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := s.tx.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// projectOf loads a project of this workspace.
func projectOf(db reader, c *ctx, id int64) (Row, error) {
	p, err := db.One("SELECT * FROM projects WHERE id=? AND workspace_id=?", id, c.WSID())
	if err == nil && p == nil {
		err = platform.ErrNotFound
	}
	return p, err
}

// Seat is a seat of a project with its document.
type Seat struct {
	Row
	Holds  []Shape
	Needs  []int64
	Checks []string
}

func seatOf(r Row) *Seat {
	s := &Seat{Row: r, Checks: lines(r.S("checks"))}
	_ = json.Unmarshal([]byte(r.S("holds")), &s.Holds)
	_ = json.Unmarshal([]byte(r.S("needs")), &s.Needs)
	return s
}

// Say writes a stored amount for a form. base is how many of the stored units make one.
func (s *Seat) Say(key string, base int64) string { return hundredths(s.I(key) * 100 / base) }

func seatsOf(db reader, project int64) ([]*Seat, error) {
	rs, err := db.All("SELECT * FROM seats WHERE project_id=? ORDER BY pos", project)
	if err != nil {
		return nil, err
	}
	out := []*Seat{}
	for _, r := range rs {
		out = append(out, seatOf(r))
	}
	return out, nil
}

func byID(ss []*Seat, id int64) *Seat {
	for _, s := range ss {
		if s.I("id") == id {
			return s
		}
	}
	return nil
}

// kindsOf maps every letter of a project to its kind.
func kindsOf(ss []*Seat) map[string]string {
	m := map[string]string{}
	for _, s := range ss {
		for _, h := range s.Holds {
			m[h.Letter] = h.Kind
		}
	}
	return m
}

// entriesOf reads the working copy of a document, or of all documents of a project when seat is 0.
func entriesOf(db reader, project, seat int64) ([]Entry, error) {
	q, args := "SELECT * FROM entries WHERE project_id=? AND live=1", []any{project}
	if seat > 0 {
		q, args = q+" AND seat_id=?", append(args, seat)
	}
	rs, err := db.All(q+" ORDER BY seat_id,place,id", args...)
	if err != nil {
		return nil, err
	}
	q = "SELECT l.entry_id,l.target FROM links l JOIN entries e ON e.id=l.entry_id WHERE e.project_id=? AND e.live=1"
	if seat > 0 {
		q += " AND e.seat_id=?"
	}
	ls, err := db.All(q, args...)
	if err != nil {
		return nil, err
	}
	to := map[int64][]string{}
	for _, l := range ls {
		to[l.I("entry_id")] = append(to[l.I("entry_id")], l.S("target"))
	}
	out := make([]Entry, 0, len(rs))
	for _, r := range rs {
		k := to[r.I("id")]
		slices.SortFunc(k, compareNo)
		out = append(out, Entry{ID: r.I("id"), Letter: r.S("letter"), N: r.I("n"), Title: r.S("title"), Body: r.S("body"), Lines: r.S("lines"), Effort: r.I("effort"), Links: k, State: r.S("state"), Row: r})
	}
	return out, nil
}

func compareNo(a, b string) int {
	x, y := noForm.FindStringSubmatch(a), noForm.FindStringSubmatch(b)
	if x == nil || y == nil || x[1] != y[1] {
		return strings.Compare(a, b)
	}
	return int(Row{"n": x[2]}.I("n") - Row{"n": y[2]}.I("n"))
}

// signedOf reads the last signed version of a document, with the present state of its tasks and cases.
func signedOf(db reader, s *Seat) (Row, string, []Entry, error) {
	v, err := db.One("SELECT * FROM versions WHERE seat_id=? AND n=?", s.I("id"), s.I("version"))
	if err != nil || v == nil {
		return nil, "", nil, err
	}
	intro, es := unpack(v.S("body"))
	st, err := db.All("SELECT id,state FROM entries WHERE seat_id=? AND state<>''", s.I("id"))
	if err != nil {
		return nil, "", nil, err
	}
	by := map[int64]string{}
	for _, r := range st {
		by[r.I("id")] = r.S("state")
	}
	for i := range es {
		es[i].State = by[es[i].ID]
	}
	return v, intro, es, nil
}

// beforeOf reads the signed entries of all documents that a document needs.
func beforeOf(db reader, ss []*Seat, s *Seat) ([]Entry, error) {
	out := []Entry{}
	for _, n := range s.Needs {
		if q := byID(ss, n); q != nil {
			_, _, es, err := signedOf(db, q)
			if err != nil {
				return nil, err
			}
			out = append(out, es...)
		}
	}
	return out, nil
}

// leads reports whether this person may decide about seats, ceilings and the end of a project.
func leads(c *ctx, p Row) bool {
	return c.Can("manager") || c.Can("editor") && p.I("user_id") == c.UID()
}

// sits reports whether this person writes and signs a document. In a seat of the model the lead signs, never the model.
func sits(c *ctx, p Row, s *Seat) bool {
	if s.S("sits") == "model" {
		return leads(c, p)
	}
	return c.Can("editor") && s.I("holder") == c.UID()
}

// allowed reports whether a member can take a seat.
func allowed(db reader, ws, uid int64) bool {
	return db.Int("SELECT COUNT(*) FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.user_id=? AND m.role<>'viewer' AND u.status='active'", ws, uid) > 0
}

// act is one change of a project: everything in it happens or nothing.
type act struct {
	store
	s     *service
	p     Row
	uid   int64
	after []func()
	seats []*Seat
}

// later runs fn once the change is stored.
func (a *act) later(fn func()) { a.after = append(a.after, fn) }

func (a *act) pid() int64 { return a.p.I("id") }

// load reads the seats again after they changed.
func (a *act) load() (err error) { a.seats, err = seatsOf(a, a.pid()); return err }

// log writes one line of the history.
func (a *act) log(seat int64, what, text string) error {
	_, err := a.Insert("events", Row{"project_id": a.pid(), "seat_id": seat, "user_id": a.uid, "what": what, "text": clean(text, 2000), "created_at": a.s.now()})
	return err
}

// seat finds a seat of this project.
func (a *act) seat(id int64) (*Seat, error) {
	if s := byID(a.seats, id); s != nil {
		return s, nil
	}
	return nil, platform.ErrNotFound
}

// set changes a seat and its copy in memory. With touch, open pages of the document are out of date.
func (a *act) set(s *Seat, touch bool, r Row) error {
	r["touched_at"] = a.s.now()
	if touch {
		r["rev"] = s.I("rev") + 1
	}
	sets, args := []string{}, []any{}
	for k, v := range r {
		sets, args = append(sets, k+"=?"), append(args, v)
		s.Row[k] = v
	}
	return a.Run("UPDATE seats SET "+strings.Join(sets, ",")+" WHERE id=?", append(args, s.I("id"))...)
}

func (a *act) active() bool { return a.p.S("status") == "active" }

const isClosed = platform.UserError("This project is closed. Its documents can be read, not changed.")

// change is the only way to alter a project. load finds it inside the transaction.
func (s *service) change(uid int64, load func(store) (Row, error), fn func(*act) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	x := &act{store: store{t}, s: s, uid: uid}
	if x.p, err = load(x.store); err != nil {
		return err
	}
	if err := x.load(); err != nil {
		return err
	}
	if err := fn(x); err != nil {
		return err
	}
	if err := x.settle(); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return err
	}
	for _, f := range x.after {
		f()
	}
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", x.p.I("workspace_id")), "project", Row{"id": x.pid()})
	s.nudge()
	return nil
}

// do changes a project on behalf of a person.
func (s *service) do(c *ctx, project int64, fn func(*act) error) error {
	return s.change(c.UID(), func(db store) (Row, error) { return projectOf(db, c, project) }, fn)
}

// write is do for a project that must still be running.
func (s *service) write(c *ctx, project int64, fn func(*act) error) error {
	return s.do(c, project, func(x *act) error {
		if !x.active() {
			return isClosed
		}
		return fn(x)
	})
}

// own changes a project on behalf of the program itself.
func (s *service) own(project int64, fn func(*act) error) error {
	return s.change(0, func(db store) (Row, error) {
		p, err := db.One("SELECT * FROM projects WHERE id=?", project)
		if err == nil && p == nil {
			err = platform.ErrNotFound
		}
		return p, err
	}, fn)
}

// notify tells a person something once the change is stored, unless it was their own doing.
func (a *act) notify(uid int64, title, href string) {
	if uid > 0 && uid != a.uid {
		a.later(func() { a.s.a.Notify(uid, title, href) })
	}
}

func seatHref(id int64) string { return fmt.Sprintf("/app/seats/%d", id) }

// desk is the person who has to act for a seat: its holder, or the lead when the model sits there or nobody.
func (a *act) desk(s *Seat) int64 {
	if h := s.I("holder"); h > 0 && s.S("sits") != "model" {
		return h
	}
	return a.p.I("user_id")
}

// settle runs at the end of every change: documents become ready when everything they need is signed.
func (a *act) settle() error {
	if !a.active() {
		return a.Run("UPDATE jobs SET status='withdrawn',say='The project was closed before this request was sent.',ended_at=? WHERE project_id=? AND status='waiting'", a.s.now(), a.pid())
	}
	for _, s := range a.seats {
		if s.S("status") != waiting && s.S("status") != ready {
			continue
		}
		can := true
		for _, n := range s.Needs {
			q := byID(a.seats, n)
			can = can && q != nil && q.S("status") == signed
		}
		if can && s.S("status") == waiting {
			if err := a.set(s, false, Row{"status": ready}); err != nil {
				return err
			}
			if s.S("sits") != "model" && len(s.Needs) > 0 {
				a.notify(a.desk(s), "“"+short(s.S("doc"))+"” of “"+short(a.p.S("title"))+"” can begin", seatHref(s.I("id")))
			}
		} else if !can && s.S("status") == ready {
			if err := a.set(s, false, Row{"status": waiting}); err != nil {
				return err
			}
		}
		if s.S("status") == ready && s.S("sits") == "model" && !s.B("asked") && a.p.B("use_model") && a.s.model(a.p.I("workspace_id")).Ready() {
			uid := a.uid
			a.uid = 0
			err := a.begin(s)
			if err == nil {
				err = a.queue(s, "")
			}
			a.uid = uid
			if err != nil && !asUser(err) {
				return err
			}
		}
	}
	return nil
}

// model is the connection a workspace uses, its own or the shared one.
func (s *service) model(ws int64) agent.Model {
	t := .3
	w, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if w.S("llm_base") != "" && w.S("llm_model") != "" {
		return agent.Model{Base: w.S("llm_base"), Name: w.S("llm_model"), Key: s.a.Open(w.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: mostTokens}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: mostTokens}
}

// tick frees the seats of people who left the workspace or may only read now, and finds a lead for their projects.
func (s *service) tick(context.Context) {
	gone := "NOT EXISTS(SELECT 1 FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=p.workspace_id AND m.user_id=%s AND m.role<>'viewer' AND u.status='active')"
	ps, err := s.a.DB.All("SELECT DISTINCT p.id FROM projects p LEFT JOIN seats k ON k.project_id=p.id WHERE p.status='active' AND (k.holder>0 AND " + fmt.Sprintf(gone, "k.holder") + " OR " + fmt.Sprintf(gone, "p.user_id") + ") LIMIT 200")
	if err != nil {
		return
	}
	for _, p := range ps {
		_ = s.own(p.I("id"), func(a *act) error { return a.vacate() })
	}
}

func (a *act) vacate() error {
	ws := a.p.I("workspace_id")
	if !allowed(a, ws, a.p.I("user_id")) {
		o := a.Int("SELECT user_id FROM members WHERE workspace_id=? AND role='owner' ORDER BY rowid LIMIT 1", ws)
		if o == 0 || !allowed(a, ws, o) {
			return nil
		}
		if err := a.Run("UPDATE projects SET user_id=?,rev=rev+1 WHERE id=?", o, a.pid()); err != nil {
			return err
		}
		a.p["user_id"] = o
		if err := a.log(0, "got a new lead", "The person who led it can no longer do so. The owner of the workspace takes over."); err != nil {
			return err
		}
		a.notify(o, "You now lead “"+short(a.p.S("title"))+"”", fmt.Sprintf("/app/projects/%d", a.pid()))
	}
	for _, s := range a.seats {
		if h := s.I("holder"); h > 0 && !allowed(a, ws, h) {
			if err := a.set(s, false, Row{"holder": 0}); err != nil {
				return err
			}
			if err := a.log(s.I("id"), "seat became free", "The person who had it can no longer do the work. The document stays as it was."); err != nil {
				return err
			}
			a.notify(a.p.I("user_id"), "The seat “"+short(s.S("name"))+"” of “"+short(a.p.S("title"))+"” is free", seatHref(s.I("id")))
		}
	}
	return nil
}

// Setup adds the product to the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(bg, a)
	if err := s.prepare(); err != nil {
		return err
	}
	s.start()
	return nil
}

func (s *service) prepare() error {
	if _, err := s.a.DB.Exec(schema); err != nil {
		return err
	}
	if err := s.modules(); err != nil {
		return err
	}
	s.procedureRoutes()
	s.projectRoutes()
	s.seatRoutes()
	s.entryRoutes()
	s.modelRoutes()
	s.exportRoutes()
	s.apiRoutes()
	s.a.Dashboard = s.mine
	s.a.Starter = s.starter
	return s.recover()
}
