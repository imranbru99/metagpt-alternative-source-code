package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

// shape finds the sort of an entry in a document.
func (s *Seat) shape(letter string) Shape {
	for _, h := range s.Holds {
		if h.Letter == letter {
			return h
		}
	}
	return Shape{}
}

// number gives out the next number of a letter. Numbers are never used twice, also not after a deletion.
func (a *act) number(letter string) (int64, error) {
	r, err := a.One("INSERT INTO counters(project_id,letter,n) VALUES(?,?,1) ON CONFLICT(project_id,letter) DO UPDATE SET n=n+1 RETURNING n", a.pid(), letter)
	return r.I("n"), err
}

func (a *act) link(id int64, to []string) error {
	if err := a.Run("DELETE FROM links WHERE entry_id=?", id); err != nil {
		return err
	}
	for _, t := range to {
		if err := a.Run("INSERT OR IGNORE INTO links(entry_id,target) VALUES(?,?)", id, t); err != nil {
			return err
		}
	}
	return nil
}

// add stores a new entry at the end of a document.
func (a *act) add(s *Seat, e Entry, origin string) (Entry, error) {
	if s.shape(e.Letter).Letter == "" {
		return e, userErr("This document does not hold entries with the letter " + e.Letter + ".")
	}
	if a.Int("SELECT COUNT(*) FROM entries WHERE seat_id=? AND live=1", s.I("id")) >= mostEntries {
		return e, userErr(fmt.Sprintf("A document holds at most %d entries.", mostEntries))
	}
	var err error
	if e.N, err = a.number(e.Letter); err != nil {
		return e, err
	}
	place := a.Int("SELECT COALESCE(MAX(place),0)+1 FROM entries WHERE seat_id=?", s.I("id"))
	e.ID, err = a.Insert("entries", Row{"project_id": a.pid(), "seat_id": s.I("id"), "letter": e.Letter, "n": e.N, "title": e.Title, "body": e.Body, "lines": e.Lines, "effort": e.Effort, "origin": origin, "user_id": a.uid, "place": place, "created_at": a.s.now(), "touched_at": a.s.now()})
	if err != nil {
		return e, err
	}
	if err := a.link(e.ID, e.Links); err != nil {
		return e, err
	}
	return e, a.taken(s, e.Links)
}

// taken settles the marks “was added” for numbers that this document now refers to.
func (a *act) taken(s *Seat, links []string) error {
	for _, l := range links {
		if err := a.Run("UPDATE doubts SET status='corrected',user_id=?,note='An entry refers to it now.',closed_at=? WHERE seat_id=? AND entry_id=0 AND what='added' AND cause=? AND status='open'", a.uid, a.s.now(), s.I("id"), l); err != nil {
			return err
		}
	}
	return nil
}

// readLinks checks that the numbers a person typed exist in the signed documents this one builds on.
func (a *act) readLinks(s *Seat, text string) ([]string, error) {
	before, err := beforeOf(a, a.seats, s)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, e := range before {
		have[e.No()] = true
	}
	out := []string{}
	for _, w := range strings.FieldsFunc(strings.ToUpper(text), func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		if !noForm.MatchString(w) {
			return nil, userErr("“" + short(w) + "” is not a number such as R3.")
		}
		if !have[w] {
			return nil, userErr(w + " is not in a signed document that this one builds on.")
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, compareNo)
	return out, nil
}

// form reads an entry from a form or a request.
func (a *act) form(s *Seat, letter string, get func(string) string) (Entry, error) {
	h := s.shape(letter)
	e := Entry{Letter: letter, Title: line(get("title"), 200), Body: clean(get("body"), 20000)}
	if h.Letter == "" {
		return e, userErr("Choose what kind of entry it is.")
	}
	if e.Title == "" {
		return e, userErr("Give the entry a title.")
	}
	if kindOf(h.Kind).Lines != "" {
		ls := lines(clean(get("lines"), 20000))
		if len(ls) > 200 {
			return e, userErr("An entry has at most 200 lines.")
		}
		e.Lines = strings.Join(ls, "\n")
	}
	if h.Kind == kTask {
		n, ok := amount(get("effort"))
		if !ok {
			return e, userErr("Write the effort as a number of days, for example 1.5.")
		}
		e.Effort = n
		e.Lines = strings.Join(numbers(strings.ToUpper(e.Lines)), ", ")
	}
	var err error
	e.Links, err = a.readLinks(s, get("links"))
	return e, err
}

// circleAfter refuses a task that would wait for itself.
func (a *act) circleAfter(s *Seat, e Entry) error {
	if s.shape(e.Letter).Kind != kTask {
		return nil
	}
	es, err := entriesOf(a, a.pid(), s.I("id"))
	if err != nil {
		return err
	}
	order, needs := []string{}, map[string][]string{}
	for _, x := range es {
		if x.ID == e.ID {
			x.Lines = e.Lines
		}
		if s.shape(x.Letter).Kind == kTask {
			order = append(order, x.No())
			needs[x.No()] = refsIn(kTask, x.Lines)
		}
	}
	for _, r := range refsIn(kTask, e.Lines) {
		if !slices.Contains(order, r) {
			return userErr(r + " is not a task of this document.")
		}
	}
	if c := Circle(order, needs); c != nil {
		return userErr("Then nothing could begin: " + strings.Join(c, " waits for ") + ".")
	}
	return nil
}

// save replaces the text of an entry. rev is the state the writer has read.
func (a *act) save(s *Seat, id, rev int64, e Entry) error {
	n, err := a.Changed("UPDATE entries SET title=?,body=?,lines=?,effort=?,origin=CASE WHEN origin='model' THEN 'both' ELSE origin END,user_id=?,rev=rev+1,touched_at=? WHERE id=? AND seat_id=? AND live=1 AND rev=?", e.Title, e.Body, e.Lines, e.Effort, a.uid, a.s.now(), id, s.I("id"), rev)
	if err != nil {
		return err
	}
	if n == 0 {
		return errStale
	}
	if err := a.link(id, e.Links); err != nil {
		return err
	}
	return a.taken(s, e.Links)
}

var errStale = errors.New("changed in the meantime")

// remove takes an entry out of a document. Its number stays used.
func (a *act) remove(s *Seat, e Entry) error {
	es, err := entriesOf(a, a.pid(), s.I("id"))
	if err != nil {
		return err
	}
	by := []string{}
	for _, x := range es {
		if x.ID != e.ID && slices.Contains(refsIn(s.shape(x.Letter).Kind, x.Lines), e.No()) && s.shape(x.Letter).Kind != kText {
			by = append(by, x.No())
		}
	}
	if len(by) > 0 {
		return userErr(e.No() + " is mentioned by " + strings.Join(by, ", ") + " in this document. Change that first.")
	}
	if err := a.Run("UPDATE entries SET live=0,touched_at=? WHERE id=?", a.s.now(), e.ID); err != nil {
		return err
	}
	if err := a.Run("UPDATE doubts SET status='corrected',user_id=?,note='The entry was removed.',closed_at=? WHERE entry_id=? AND status='open'", a.uid, a.s.now(), e.ID); err != nil {
		return err
	}
	if err := a.set(s, true, Row{}); err != nil {
		return err
	}
	return a.log(s.I("id"), "removed", e.No()+" "+e.Title)
}

func (a *act) entry(id int64) (*Seat, Entry, error) {
	r, err := a.One("SELECT * FROM entries WHERE id=? AND project_id=? AND live=1", id, a.pid())
	if err != nil {
		return nil, Entry{}, err
	}
	if r == nil {
		return nil, Entry{}, platform.ErrNotFound
	}
	s, err := a.seat(r.I("seat_id"))
	return s, Entry{ID: id, Letter: r.S("letter"), N: r.I("n"), Title: r.S("title"), Body: r.S("body"), Lines: r.S("lines"), Effort: r.I("effort"), State: r.S("state"), Row: r}, err
}

// importPaper adds the entries of a text to a document. All get new numbers, and references inside the text follow.
func (a *act) importPaper(s *Seat, p Paper) (added int, lost []string, err error) {
	before, err := beforeOf(a, a.seats, s)
	if err != nil {
		return 0, nil, err
	}
	have := map[string]bool{}
	for _, e := range before {
		have[e.No()] = true
	}
	now := map[string]string{}
	out := []Entry{}
	for _, e := range p.Entries {
		old := e.No()
		keep := []string{}
		for _, l := range e.Links {
			if have[l] {
				keep = append(keep, l)
			} else {
				lost = append(lost, l)
			}
		}
		e.Links = keep
		n := e.N
		if e, err = a.add(s, e, "import"); err != nil {
			return 0, nil, err
		}
		if n > 0 {
			if now[old] != "" {
				return 0, nil, userErr("The number " + old + " occurs twice in the text.")
			}
			now[old] = e.No()
		}
		out = append(out, e)
	}
	for _, e := range out {
		if s.shape(e.Letter).Kind == kText || e.Lines == "" {
			continue
		}
		t := refsForm.ReplaceAllStringFunc(e.Lines, func(x string) string {
			if v := now[x]; v != "" {
				return v
			}
			return x
		})
		if s.shape(e.Letter).Kind == kTask {
			ns := []string{}
			for _, x := range numbers(e.Lines) {
				if now[x] != "" {
					ns = append(ns, now[x])
				} else {
					lost = append(lost, x)
				}
			}
			t = strings.Join(ns, ", ")
		}
		if t != e.Lines {
			if err := a.Run("UPDATE entries SET lines=? WHERE id=?", t, e.ID); err != nil {
				return 0, nil, err
			}
		}
		if s.shape(e.Letter).Kind == kTask {
			e.Lines = t
		}
	}
	if len(out) > 0 {
		for _, h := range s.Holds {
			if h.Kind == kTask {
				if err := a.circleAfter(s, Entry{Letter: h.Letter}); err != nil {
					return 0, nil, err
				}
			}
		}
	}
	if p.Intro != "" && s.S("intro") == "" {
		if err := a.set(s, true, Row{"intro": p.Intro}); err != nil {
			return 0, nil, err
		}
	} else if err := a.set(s, true, Row{}); err != nil {
		return 0, nil, err
	}
	return len(out), lost, a.log(s.I("id"), "imported", plural(int64(len(out)), "entry"))
}

// mark notes that a task is done or how a case ended. It is not part of the signed text.
func (a *act) result(s *Seat, e Entry, state, note string) error {
	k := s.shape(e.Letter).Kind
	ok := state == "" || k == kTask && state == "done" || k == kCheck && (state == "passed" || state == "failed")
	if !ok {
		return userErr("A task can be done, a case can be passed or failed.")
	}
	if k == kTask && state == "done" {
		es, err := entriesOf(a, a.pid(), s.I("id"))
		if err != nil {
			return err
		}
		open := []string{}
		for _, r := range refsIn(kTask, e.Lines) {
			for _, x := range es {
				if x.No() == r && x.State != "done" {
					open = append(open, r)
				}
			}
		}
		if len(open) > 0 {
			return userErr(e.No() + " waits for " + strings.Join(open, ", ") + ".")
		}
	}
	if err := a.Run("UPDATE entries SET state=?,state_by=?,state_note=?,state_at=? WHERE id=?", state, a.uid, line(note, 500), a.s.now(), e.ID); err != nil {
		return err
	}
	if state == "" {
		state = "open again"
	}
	return a.log(s.I("id"), "noted", e.No()+" is "+state+". "+note)
}

func (s *service) projectOfEntry(id int64) int64 {
	return s.a.DB.Int("SELECT project_id FROM entries WHERE id=?", id)
}

func (s *service) entryRoutes() {
	a := s.a
	id := func(c *ctx) int64 { return c.ID("id") }
	a.Member("GET /app/seats/{id}/entry", "editor", func(c *ctx) error { return s.entryForm(c, id(c), 0, nil, 200, "") })
	a.Member("GET /app/entries/{id}", "viewer", s.entryPage)
	a.Member("GET /app/entries/{id}/edit", "editor", func(c *ctx) error {
		return s.entryForm(c, a.DB.Int("SELECT seat_id FROM entries WHERE id=? AND live=1", id(c)), id(c), nil, 200, "")
	})
	a.Member("POST /app/seats/{id}/entries", "editor", func(c *ctx) error {
		no := ""
		err := s.open(c, id(c), func(x *act, k *Seat) error {
			e, err := x.form(k, c.F("letter"), c.F)
			if err != nil {
				return err
			}
			if err = x.circleAfter(k, e); err != nil {
				return err
			}
			e, err = x.add(k, e, "person")
			no = e.No()
			if err != nil {
				return err
			}
			return x.set(k, true, Row{})
		})
		if asUser(err) {
			return s.entryForm(c, id(c), 0, c.F, 422, err.Error())
		}
		if err != nil {
			return err
		}
		if c.F("more") != "" {
			return c.Go(seatHref(id(c))+"/entry?letter="+c.F("letter"), no+" is in the document. Here is the next one.")
		}
		return c.Go(seatHref(id(c))+"#"+no, no+" is in the document.")
	})
	a.Member("POST /app/entries/{id}", "editor", func(c *ctx) error {
		seat, no := a.DB.Int("SELECT seat_id FROM entries WHERE id=?", id(c)), ""
		err := s.open(c, seat, func(x *act, k *Seat) error {
			_, old, err := x.entry(id(c))
			if err != nil {
				return err
			}
			e, err := x.form(k, old.Letter, c.F)
			if err != nil {
				return err
			}
			e.ID, e.N, no = old.ID, old.N, old.No()
			if err := x.circleAfter(k, e); err != nil {
				return err
			}
			if err := x.save(k, e.ID, Row{"n": c.F("rev")}.I("n"), e); err != nil {
				return err
			}
			if c.F("settles") != "" {
				ds, err := x.All("SELECT * FROM doubts WHERE entry_id=? AND status='open'", e.ID)
				if err != nil {
					return err
				}
				for _, d := range ds {
					if err := x.settleDoubt(d, "corrected", "The entry was changed."); err != nil {
						return err
					}
				}
			}
			return x.set(k, true, Row{})
		})
		if errors.Is(err, errStale) {
			return s.entryForm(c, seat, id(c), c.F, 409, "Somebody changed this entry while you were writing. Your text is still here, theirs is shown below it. Put both together and save.")
		}
		if asUser(err) && a.DB.Int("SELECT COUNT(*) FROM seats k JOIN projects p ON p.id=k.project_id WHERE k.id=? AND p.workspace_id=?", seat, c.WSID()) > 0 {
			return s.entryForm(c, seat, id(c), c.F, 422, err.Error())
		}
		if err != nil {
			return err
		}
		return c.Go(seatHref(seat)+"#"+no, "Saved.")
	})
	a.Member("POST /app/entries/{id}/delete", "editor", func(c *ctx) error {
		seat := a.DB.Int("SELECT seat_id FROM entries WHERE id=?", id(c))
		err := s.open(c, seat, func(x *act, k *Seat) error {
			_, e, err := x.entry(id(c))
			if err != nil {
				return err
			}
			return x.remove(k, e)
		})
		return s.back(c, seatHref(seat), "Removed. Its number will not be used again.", err)
	})
	a.Member("POST /app/entries/{id}/move", "editor", func(c *ctx) error {
		seat := a.DB.Int("SELECT seat_id FROM entries WHERE id=?", id(c))
		err := s.open(c, seat, func(x *act, k *Seat) error {
			_, e, err := x.entry(id(c))
			if err != nil {
				return err
			}
			cmp, ord := "<", "DESC"
			if c.F("to") == "down" {
				cmp, ord = ">", "ASC"
			}
			o, err := x.One("SELECT id,place FROM entries WHERE seat_id=? AND live=1 AND letter=? AND place"+cmp+"? ORDER BY place "+ord+" LIMIT 1", seat, e.Letter, e.Row.I("place"))
			if err != nil || o == nil {
				return err
			}
			if err := x.Run("UPDATE entries SET place=? WHERE id=?", o.I("place"), e.ID); err != nil {
				return err
			}
			if err := x.Run("UPDATE entries SET place=? WHERE id=?", e.Row.I("place"), o.I("id")); err != nil {
				return err
			}
			return x.set(k, true, Row{})
		})
		return s.back(c, seatHref(seat)+"#e"+c.R.PathValue("id"), "", err)
	})
	a.Member("POST /app/entries/{id}/result", "editor", func(c *ctx) error {
		seat := int64(0)
		err := s.write(c, s.projectOfEntry(id(c)), func(x *act) error {
			k, e, err := x.entry(id(c))
			if err != nil {
				return err
			}
			seat = k.I("id")
			return x.result(k, e, c.F("state"), c.F("note"))
		})
		return s.back(c, s.from(c, seatHref(seat)), "Noted.", err)
	})
	a.Member("POST /app/seats/{id}/import", "editor", func(c *ctx) error {
		n, lost := 0, []string{}
		err := s.open(c, id(c), func(x *act, k *Seat) error {
			t := c.F("text")
			if t == "" {
				f, _, err := c.R.FormFile("file")
				if err != nil {
					return userErr("Choose a file or paste a text.")
				}
				defer f.Close()
				if t, err = readAll(f, 4<<20); err != nil {
					return err
				}
			}
			p, err := ReadPaper(t, k.Holds)
			if err != nil {
				return err
			}
			n, lost, err = x.importPaper(k, p)
			return err
		})
		msg := plural(int64(n), "entry") + " imported with new numbers."
		if len(lost) > 0 {
			slices.SortFunc(lost, compareNo)
			lost = slices.Compact(lost)
			msg += " Left out, because they are not here: " + platform.Trunc(300, strings.Join(lost, ", ")) + "."
		}
		return s.back(c, seatHref(id(c)), msg, err)
	})
}
