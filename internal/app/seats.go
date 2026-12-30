package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

func asUser(err error) bool { return errors.As(err, new(platform.UserError)) }

// neighbour finds a seat next to s in the chain that this person already has.
func (a *act) neighbour(s *Seat, uid int64) *Seat {
	for _, o := range a.seats {
		if o != s && o.I("holder") == uid && o.S("sits") != "model" && (slices.Contains(s.Needs, o.I("id")) || slices.Contains(o.Needs, s.I("id"))) {
			return o
		}
	}
	return nil
}

// place gives a seat to a person (or to nobody) and says who writes in it.
func (a *act) place(s *Seat, uid int64, sits string) error {
	if !slices.Contains([]string{"person", "model", "both"}, sits) {
		return userErr("Choose who writes in this seat.")
	}
	if sits == "model" {
		uid = 0
	}
	if uid > 0 {
		if !allowed(a, a.p.I("workspace_id"), uid) {
			return userErr("This person cannot take a seat. They have to be a member of the workspace who may write.")
		}
		if n := a.neighbour(s, uid); n != nil && a.p.B("apart") {
			return userErr("This person already has the seat “" + n.S("name") + "”, which hands documents to this one or gets them from it. The project keeps neighbouring seats apart.")
		}
	}
	if s.I("holder") == uid && s.S("sits") == sits {
		return nil
	}
	was := s.I("holder")
	r := Row{"holder": uid, "sits": sits}
	if s.S("sits") != sits {
		r["asked"] = 0
		if sits == "model" && s.S("status") != ready && s.S("status") != waiting {
			r["asked"] = 1 // a document that has begun is not rewritten by itself
		}
	}
	if err := a.set(s, false, r); err != nil {
		return err
	}
	who := "nobody"
	if sits == "model" {
		who = "the model; the lead signs"
	} else if uid > 0 {
		who = a.name(uid)
		if sits == "both" {
			who += ", with drafts by the model"
		}
	}
	a.notify(uid, "You have the seat “"+short(s.S("name"))+"” in “"+short(a.p.S("title"))+"”", seatHref(s.I("id")))
	if was != uid {
		a.notify(was, "The seat “"+short(s.S("name"))+"” in “"+short(a.p.S("title"))+"” was given to somebody else", seatHref(s.I("id")))
	}
	return a.log(s.I("id"), "seat given to", who)
}

func (a *act) name(uid int64) string {
	u, _ := a.One("SELECT name FROM users WHERE id=?", uid)
	if u == nil {
		return "somebody who has left"
	}
	return u.S("name")
}

// begin takes the needed documents over and opens the own one.
func (a *act) begin(s *Seat) error {
	if s.S("status") != ready {
		return userErr("This document cannot begin now.")
	}
	rests := []string{}
	for _, n := range s.Needs {
		q, err := a.seat(n)
		if err != nil {
			return err
		}
		if err := a.Run("INSERT INTO bases(seat_id,need_id,version) VALUES(?,?,?) ON CONFLICT(seat_id,need_id) DO UPDATE SET version=excluded.version", s.I("id"), n, q.I("version")); err != nil {
			return err
		}
		rests = append(rests, fmt.Sprintf("%s, version %d", q.S("doc"), q.I("version")))
	}
	if err := a.set(s, true, Row{"status": writing}); err != nil {
		return err
	}
	if len(rests) == 0 {
		return a.log(s.I("id"), "began", "")
	}
	return a.log(s.I("id"), "took over", strings.Join(rests, "; "))
}

// sheet gathers what the checklist of a document looks at.
func sheetOf(db reader, ss []*Seat, s *Seat) (Sheet, error) {
	sh := Sheet{Kinds: kindsOf(ss)}
	var err error
	if sh.Own, err = entriesOf(db, s.I("project_id"), s.I("id")); err != nil {
		return sh, err
	}
	if sh.Before, err = beforeOf(db, ss, s); err != nil {
		return sh, err
	}
	sh.Questions = db.Int("SELECT COUNT(*) FROM remarks WHERE seat_id=? AND kind='question' AND status='open'", s.I("id"))
	sh.Doubts = db.Int("SELECT COUNT(*) FROM doubts WHERE seat_id=? AND status='open'", s.I("id"))
	for _, n := range s.Needs {
		if q := byID(ss, n); q != nil && q.S("status") != signed {
			sh.Stale = append(sh.Stale, "“"+q.S("doc")+"” is being changed. It has to be signed again first.")
		}
	}
	return sh, nil
}

// refusal lists the reasons why a document cannot be handed over.
type refusal struct{ fs []Finding }

func (r refusal) Error() string {
	out := []string{}
	for _, f := range r.fs {
		if len(f.Why) > 0 {
			out = append(out, strings.Join(f.Why, " "))
		}
	}
	return "Not handed over. " + strings.Join(out, " ")
}

// sign stores a version with the name of a person and hands it to the next seats. Only people get here: the queue of
// the model has no way to call it.
func (a *act) sign(s *Seat, rev int64, confirmed []string, note string) error {
	if a.uid == 0 {
		return platform.ErrForbidden
	}
	if s.S("status") != writing {
		return userErr("This document is not open for writing, so there is nothing to sign.")
	}
	if s.I("rev") != rev {
		return userErr("The document changed after you opened this page. Read it again, then sign.")
	}
	sh, err := sheetOf(a, a.seats, s)
	if err != nil {
		return err
	}
	fs, bad := Check(sh, s.Checks), false
	for i, f := range fs {
		if f.Person {
			if slices.Contains(confirmed, f.Text) {
				fs[i].OK = true
			} else {
				fs[i].Why = []string{"Not confirmed: " + f.Text + "."}
			}
		}
		bad = bad || !fs[i].OK
	}
	if bad {
		return refusal{fs}
	}
	said := []string{}
	for _, f := range fs {
		if f.Person {
			said = append(said, f.Text)
		}
	}
	oldIntro, old, first := "", []Entry(nil), s.I("version") == 0
	if !first {
		if _, oldIntro, old, err = signedOf(a, s); err != nil {
			return err
		}
	}
	rests := map[string]int64{}
	for _, n := range s.Needs {
		if q := byID(a.seats, n); q != nil {
			rests[q.S("doc")] = q.I("version")
		}
	}
	body, hash := hashOf(s.S("intro"), sh.Own)
	cj, _ := json.Marshal(said)
	rj, _ := json.Marshal(rests)
	v := s.I("version") + 1
	if _, err := a.Insert("versions", Row{"project_id": a.pid(), "seat_id": s.I("id"), "n": v, "body": body, "hash": hash, "user_id": a.uid, "signer": a.name(a.uid), "confirmed": string(cj), "rests": string(rj), "note": clean(note, 1000), "created_at": a.s.now()}); err != nil {
		return err
	}
	if err := a.set(s, true, Row{"status": signed, "version": v, "returned": 0}); err != nil {
		return err
	}
	if err := a.Run("UPDATE jobs SET status='withdrawn',say='The document was signed before this request was sent.',ended_at=? WHERE seat_id=? AND status='waiting'", a.s.now(), s.I("id")); err != nil {
		return err
	}
	if err := a.log(s.I("id"), "signed", fmt.Sprintf("Version %d. %s", v, note)); err != nil {
		return err
	}
	ch := Differences(old, sh.Own)
	if oldIntro != s.S("intro") {
		ch = append(ch, Change{"", "changed", 0, oldIntro, s.S("intro")})
	}
	for _, d := range a.seats {
		if !slices.Contains(d.Needs, s.I("id")) {
			continue
		}
		if d.S("status") == waiting || d.S("status") == ready || first {
			continue
		}
		n, err := a.mark(d, s, ch, v)
		if err != nil {
			return err
		}
		if err := a.Run("INSERT INTO bases(seat_id,need_id,version) VALUES(?,?,?) ON CONFLICT(seat_id,need_id) DO UPDATE SET version=excluded.version", d.I("id"), s.I("id"), v); err != nil {
			return err
		}
		if n > 0 {
			a.notify(a.desk(d), fmt.Sprintf("“%s” changed: %s in “%s” to look at", short(s.S("doc")), plural(n, "place"), short(d.S("doc"))), seatHref(d.I("id")))
		}
	}
	return nil
}

// mark writes down for a later document what a new version changed underneath it.
func (a *act) mark(d, from *Seat, ch []Change, v int64) (int64, error) {
	es, err := entriesOf(a, a.pid(), d.I("id"))
	if err != nil {
		return 0, err
	}
	rests := map[string][]int64{}
	for _, e := range es {
		for _, l := range e.Links {
			rests[l] = append(rests[l], e.ID)
		}
	}
	for _, c := range ch {
		on := rests[c.No]
		if c.What == "added" || c.No == "" {
			on = []int64{0}
		}
		// a mark that is still open keeps the text it began with
		old, err := a.All("SELECT * FROM doubts WHERE seat_id=? AND cause=? AND status='open'", d.I("id"), c.No)
		if err != nil {
			return 0, err
		}
		for _, o := range old {
			i := slices.Index(on, o.I("entry_id"))
			what := c.What
			if o.S("what") == "added" && c.What == "changed" {
				what = "added"
				i = -2
			}
			switch {
			case o.S("what") == "added" && c.What == "removed", o.S("was") == c.Now && what == "changed":
				if err := a.settleDoubt(o, "gone back", ""); err != nil {
					return 0, err
				}
			default:
				if err := a.Run("UPDATE doubts SET what=?,now=?,to_v=? WHERE id=?", what, c.Now, v, o.I("id")); err != nil {
					return 0, err
				}
			}
			if i >= 0 {
				on = slices.Delete(slices.Clone(on), i, i+1)
			}
		}
		for _, id := range on {
			if _, err := a.Insert("doubts", Row{"project_id": a.pid(), "seat_id": d.I("id"), "entry_id": id, "cause": c.No, "cause_seat": from.I("id"), "from_v": v - 1, "to_v": v, "what": c.What, "was": c.Was, "now": c.Now, "created_at": a.s.now()}); err != nil {
				return 0, err
			}
		}
	}
	n := a.Int("SELECT COUNT(*) FROM doubts WHERE seat_id=? AND cause_seat=? AND status='open'", d.I("id"), from.I("id"))
	return n, a.set(d, true, Row{})
}

func (a *act) settleDoubt(d Row, how, note string) error {
	return a.Run("UPDATE doubts SET status=?,user_id=?,note=?,closed_at=? WHERE id=? AND status='open'", how, a.uid, clean(note, 1000), a.s.now(), d.I("id"))
}

// right confirms that a marked place still holds.
func (a *act) right(d Row, note string) error {
	s, err := a.seat(d.I("seat_id"))
	if err != nil {
		return err
	}
	if d.S("status") != "open" {
		return userErr("This mark is settled already.")
	}
	if d.S("what") == "removed" && d.I("entry_id") > 0 {
		if s.S("status") != writing {
			return userErr(d.S("cause") + " is gone, so the reference to it has to go too. Open the document for changes first.")
		}
		if err := a.Run("DELETE FROM links WHERE entry_id=? AND target=?", d.I("entry_id"), d.S("cause")); err != nil {
			return err
		}
	}
	if err := a.settleDoubt(d, "right", note); err != nil {
		return err
	}
	what := "the document as a whole"
	if e, err := a.One("SELECT letter,n FROM entries WHERE id=?", d.I("entry_id")); err == nil && e != nil {
		what = e.S("letter") + e.S("n")
	}
	if err := a.set(s, true, Row{}); err != nil {
		return err
	}
	cause := d.S("cause")
	if cause == "" {
		cause = "the opening text"
	}
	return a.log(s.I("id"), "confirmed as still right", what+", although "+cause+" was "+d.S("what")+". "+note)
}

// reopen opens a signed document for changes. The signed version stays valid for everybody else until the next one.
func (a *act) reopen(s *Seat, why string) error {
	if s.S("status") != signed {
		return userErr("Only a signed document can be opened again.")
	}
	if why = clean(why, 1000); why == "" {
		return userErr("Say why the document is opened again. Everybody who builds on it will read this.")
	}
	if err := a.set(s, true, Row{"status": writing}); err != nil {
		return err
	}
	for _, d := range a.seats {
		if slices.Contains(d.Needs, s.I("id")) && d.S("status") != waiting {
			a.notify(a.desk(d), "“"+short(s.S("doc"))+"” was opened for changes: "+short(why), seatHref(s.I("id")))
		}
	}
	return a.log(s.I("id"), "opened for changes", why)
}

// discard brings the last signed version back.
func (a *act) discard(s *Seat) error {
	if s.S("status") != writing || s.I("version") == 0 {
		return userErr("There is no signed version to go back to.")
	}
	if s.B("returned") {
		return userErr("The document was sent back with a question. Answer it and sign again.")
	}
	_, intro, es, err := signedOf(a, s)
	if err != nil {
		return err
	}
	if err := a.Run("UPDATE entries SET live=0,touched_at=? WHERE seat_id=? AND live=1", a.s.now(), s.I("id")); err != nil {
		return err
	}
	for i, e := range es {
		if err := a.Run("UPDATE entries SET live=1,title=?,body=?,lines=?,effort=?,place=?,rev=rev+1 WHERE id=? AND seat_id=?", e.Title, e.Body, e.Lines, e.Effort, i+1, e.ID, s.I("id")); err != nil {
			return err
		}
		if err := a.link(e.ID, e.Links); err != nil {
			return err
		}
	}
	// what was settled by the discarded changes is open again
	if err := a.Run("UPDATE OR IGNORE doubts SET status='open',closed_at=0,note='' WHERE seat_id=? AND status='corrected' AND closed_at>=(SELECT created_at FROM versions WHERE seat_id=? AND n=?)", s.I("id"), s.I("id"), s.I("version")); err != nil {
		return err
	}
	if err := a.set(s, true, Row{"status": signed, "intro": intro}); err != nil {
		return err
	}
	return a.log(s.I("id"), "gave the changes up", fmt.Sprintf("Version %d stays valid.", s.I("version")))
}

// question asks about a document or one of its entries. With back, the document returns to its author.
func (a *act) question(to *Seat, entry int64, from *Seat, body string, back, byModel bool) error {
	if body = clean(body, 4000); body == "" {
		return userErr("Write the question.")
	}
	if entry > 0 {
		if a.Int("SELECT COUNT(*) FROM entries WHERE id=? AND seat_id=?", entry, to.I("id")) == 0 {
			return platform.ErrNotFound
		}
	}
	r := Row{"project_id": a.pid(), "seat_id": to.I("id"), "entry_id": entry, "user_id": a.uid, "kind": "question", "body": body, "status": "open", "version": to.I("version"), "created_at": a.s.now()}
	if from != nil {
		r["asked_from"] = from.I("id")
	}
	if byModel {
		r["by_model"] = 1
	}
	if _, err := a.Insert("remarks", r); err != nil {
		return err
	}
	what := "asked"
	if back {
		if to.S("status") == signed {
			if err := a.set(to, true, Row{"status": writing, "returned": 1}); err != nil {
				return err
			}
			what = "sent back with a question"
		}
	}
	a.notify(a.desk(to), "A question about “"+short(to.S("doc"))+"”: "+short(body), seatHref(to.I("id")))
	return a.log(to.I("id"), what, body)
}

func (a *act) remark(id int64) (Row, *Seat, error) {
	r, err := a.One("SELECT * FROM remarks WHERE id=? AND project_id=?", id, a.pid())
	if err != nil {
		return nil, nil, err
	}
	if r == nil {
		return nil, nil, platform.ErrNotFound
	}
	s, err := a.seat(r.I("seat_id"))
	return r, s, err
}

// seatRef finds the project of a seat for the helpers below.
func (s *service) projectOfSeat(id int64) int64 {
	return s.a.DB.Int("SELECT project_id FROM seats WHERE id=?", id)
}

// onSeat runs a change of a running project for one of its seats.
func (s *service) onSeat(c *ctx, id int64, fn func(*act, *Seat) error) error {
	return s.write(c, s.projectOfSeat(id), func(x *act) error {
		k, err := x.seat(id)
		if err != nil {
			return err
		}
		return fn(x, k)
	})
}

const notYours = platform.UserError("Only the person in this seat can do that. A free seat can be taken on its page.")

// authorOnly is onSeat for the person who writes the document.
func (s *service) authorOnly(c *ctx, id int64, fn func(*act, *Seat) error) error {
	return s.onSeat(c, id, func(x *act, k *Seat) error {
		if !sits(c, x.p, k) {
			return notYours
		}
		return fn(x, k)
	})
}

// open is authorOnly for a document that is being written.
func (s *service) open(c *ctx, id int64, fn func(*act, *Seat) error) error {
	return s.authorOnly(c, id, func(x *act, k *Seat) error {
		if k.S("status") != writing {
			return userErr("This document is not open for writing.")
		}
		return fn(x, k)
	})
}

func (s *service) seatRoutes() {
	a := s.a
	id := func(c *ctx) int64 { return c.ID("id") }
	a.Member("GET /app/seats/{id}", "viewer", s.seatPage)
	a.Member("GET /app/seats/{id}/compare", "viewer", s.comparePage)
	a.Member("GET /app/seats/{id}/read", "viewer", s.versionPage)
	a.Member("POST /app/seats/{id}/take", "editor", func(c *ctx) error {
		err := s.onSeat(c, id(c), func(x *act, k *Seat) error {
			if k.S("sits") == "model" {
				return userErr("The model writes in this seat. The lead can change that under Seats and ceilings.")
			}
			if h := k.I("holder"); h > 0 && h != c.UID() && allowed(x, c.WSID(), h) {
				return userErr(x.name(h) + " already has this seat.")
			}
			return x.place(k, c.UID(), k.S("sits"))
		})
		return s.back(c, seatHref(id(c)), "The seat is yours.", err)
	})
	a.Member("POST /app/seats/{id}/leave", "editor", func(c *ctx) error {
		err := s.onSeat(c, id(c), func(x *act, k *Seat) error {
			if k.I("holder") != c.UID() {
				return notYours
			}
			x.notify(x.p.I("user_id"), "The seat “"+short(k.S("name"))+"” of “"+short(x.p.S("title"))+"” is free", seatHref(k.I("id")))
			return x.place(k, 0, k.S("sits"))
		})
		return s.back(c, seatHref(id(c)), "The seat is free. The document stays as it is.", err)
	})
	a.Member("POST /app/seats/{id}/begin", "editor", func(c *ctx) error {
		err := s.authorOnly(c, id(c), func(x *act, k *Seat) error {
			for _, n := range k.Needs {
				if q := byID(x.seats, n); q != nil && c.F(fmt.Sprintf("v%d", n)) != q.S("version") {
					return userErr("“" + q.S("doc") + "” has a newer version than the one you were shown. Read it, then take over.")
				}
			}
			return x.begin(k)
		})
		return s.back(c, seatHref(id(c)), "The document is open. Everything it builds on is linked below.", err)
	})
	a.Member("POST /app/seats/{id}/sendback", "editor", func(c *ctx) error {
		err := s.authorOnly(c, id(c), func(x *act, k *Seat) error {
			no, need := strings.ToUpper(c.F("about")), Row{"n": c.F("need")}.I("n")
			if k.S("status") == signed || k.S("status") == waiting {
				return userErr("You can send a document back while you work on the next one.")
			}
			var to *Seat
			entry := int64(0)
			if no != "" {
				m := noForm.FindStringSubmatch(no)
				if m == nil {
					return userErr("“" + short(no) + "” is not a number such as R3.")
				}
				e, err := x.One("SELECT id,seat_id FROM entries WHERE project_id=? AND letter=? AND n=? AND live=1", x.pid(), m[1], m[2])
				if err != nil {
					return err
				}
				if e == nil {
					return userErr("There is no " + no + ".")
				}
				entry, need = e.I("id"), e.I("seat_id")
			}
			if to = byID(x.seats, need); to == nil || !slices.Contains(k.Needs, need) {
				return userErr("Choose one of the documents this one builds on.")
			}
			return x.question(to, entry, k, c.F("body"), true, false)
		})
		return s.back(c, seatHref(id(c)), "Sent back. You will hear when it is signed again.", err)
	})
	a.Member("POST /app/seats/{id}/sign", "editor", func(c *ctx) error {
		_ = c.F("rev")
		err := s.authorOnly(c, id(c), func(x *act, k *Seat) error {
			return x.sign(k, Row{"n": c.F("rev")}.I("n"), c.R.PostForm["confirmed"], line(c.F("note"), 500))
		})
		if err == nil {
			c.Audit("document.sign", fmt.Sprintf("seat %d", id(c)))
		}
		return s.back(c, seatHref(id(c)), "Signed and handed over.", err)
	})
	a.Member("POST /app/seats/{id}/revise", "editor", func(c *ctx) error {
		err := s.authorOnly(c, id(c), func(x *act, k *Seat) error { return x.reopen(k, c.F("why")) })
		return s.back(c, seatHref(id(c)), "Open for changes. The others go on with the signed version until you sign again.", err)
	})
	a.Member("POST /app/seats/{id}/discard", "editor", func(c *ctx) error {
		return s.back(c, seatHref(id(c)), "The signed version is back.", s.open(c, id(c), func(x *act, k *Seat) error { return x.discard(k) }))
	})
	a.Member("GET /app/seats/{id}/intro", "editor", func(c *ctx) error { return s.introForm(c, "", 200, "") })
	a.Member("POST /app/seats/{id}/intro", "editor", func(c *ctx) error {
		text := clean(c.F("intro"), 20000)
		err := s.open(c, id(c), func(x *act, k *Seat) error {
			if platform.Hash(k.S("intro")) != c.F("was") {
				return errStale
			}
			return x.set(k, true, Row{"intro": text})
		})
		if errors.Is(err, errStale) {
			return s.introForm(c, text, 409, "Somebody changed this text while you were writing. Yours is in the field, theirs is shown below it.")
		}
		return s.back(c, seatHref(id(c)), "Saved.", err)
	})
	a.Member("POST /app/seats/{id}/ask", "editor", func(c *ctx) error {
		err := s.onSeat(c, id(c), func(x *act, k *Seat) error {
			if c.F("kind") == "comment" {
				b := clean(c.F("body"), 4000)
				if b == "" {
					return userErr("Write the comment.")
				}
				e := Row{"n": c.F("entry")}.I("n")
				if e > 0 && x.Int("SELECT COUNT(*) FROM entries WHERE id=? AND seat_id=?", e, k.I("id")) == 0 {
					return platform.ErrNotFound
				}
				_, err := x.Insert("remarks", Row{"project_id": x.pid(), "seat_id": k.I("id"), "entry_id": e, "user_id": c.UID(), "kind": "comment", "body": b, "version": k.I("version"), "created_at": s.now()})
				x.notify(x.desk(k), "A comment on “"+short(k.S("doc"))+"”", seatHref(k.I("id")))
				return err
			}
			return x.question(k, Row{"n": c.F("entry")}.I("n"), nil, c.F("body"), false, false)
		})
		return s.back(c, s.from(c, seatHref(id(c))), "Written down.", err)
	})
	remark := func(c *ctx, fn func(x *act, r Row, k *Seat) error) error {
		rid := id(c)
		p := a.DB.Int("SELECT project_id FROM remarks WHERE id=?", rid)
		return s.write(c, p, func(x *act) error {
			r, k, err := x.remark(rid)
			if err != nil {
				return err
			}
			return fn(x, r, k)
		})
	}
	a.Member("POST /app/remarks/{id}/answer", "editor", func(c *ctx) error {
		to := int64(0)
		err := remark(c, func(x *act, r Row, k *Seat) error {
			to = k.I("id")
			if !sits(c, x.p, k) {
				return userErr("The person in the seat of this document answers.")
			}
			b := clean(c.F("body"), 4000)
			if r.S("kind") != "question" || r.S("status") != "open" {
				return userErr("This question is not open.")
			}
			if b == "" {
				return userErr("Write the answer.")
			}
			x.notify(r.I("user_id"), "Your question about “"+short(k.S("doc"))+"” was answered", seatHref(k.I("id")))
			if err := x.Run("UPDATE remarks SET status='answered',answer=?,answer_by=?,answered_at=? WHERE id=?", b, c.UID(), s.now(), r.I("id")); err != nil {
				return err
			}
			if err := x.set(k, true, Row{}); err != nil {
				return err
			}
			return x.log(k.I("id"), "answered", b)
		})
		return s.back(c, s.from(c, seatHref(to)), "Answered.", err)
	})
	a.Member("POST /app/remarks/{id}/again", "editor", func(c *ctx) error {
		to := int64(0)
		err := remark(c, func(x *act, r Row, k *Seat) error {
			to = k.I("id")
			if r.I("user_id") != c.UID() || r.S("status") != "answered" {
				return userErr("Only the person who asked can ask again.")
			}
			x.notify(x.desk(k), "An answer about “"+short(k.S("doc"))+"” was not enough", seatHref(k.I("id")))
			if err := x.Run("UPDATE remarks SET status='open' WHERE id=?", r.I("id")); err != nil {
				return err
			}
			return x.set(k, true, Row{})
		})
		return s.back(c, s.from(c, seatHref(to)), "The question is open again.", err)
	})
	a.Member("POST /app/remarks/{id}/withdraw", "editor", func(c *ctx) error {
		to := int64(0)
		err := remark(c, func(x *act, r Row, k *Seat) error {
			to = k.I("id")
			if r.I("user_id") != c.UID() && !leads(c, x.p) {
				return userErr("Only the person who wrote it or the lead can take it back.")
			}
			if r.S("kind") == "question" && r.S("status") != "open" {
				return userErr("This question has an answer. It stays with the document.")
			}
			if err := x.Run("DELETE FROM remarks WHERE id=?", r.I("id")); err != nil {
				return err
			}
			return x.set(k, true, Row{})
		})
		return s.back(c, s.from(c, seatHref(to)), "Taken back.", err)
	})
	a.Member("POST /app/doubts/{id}/right", "editor", func(c *ctx) error {
		d, err := a.DB.One("SELECT * FROM doubts WHERE id=?", id(c))
		if err != nil {
			return err
		}
		err = s.write(c, d.I("project_id"), func(x *act) error {
			d, err := x.One("SELECT * FROM doubts WHERE id=?", id(c))
			if err != nil {
				return err
			}
			k, err := x.seat(d.I("seat_id"))
			if err != nil {
				return err
			}
			if !sits(c, x.p, k) && !leads(c, x.p) {
				return notYours
			}
			if v := c.F("to"); v != d.S("to_v") {
				return userErr("The document underneath changed once more. Look at the new difference first.")
			}
			return x.right(d, c.F("note"))
		})
		return s.back(c, s.from(c, seatHref(d.I("seat_id"))), "Confirmed.", err)
	})
	a.Member("POST /app/seats/{id}/hours", "editor", func(c *ctx) error {
		err := s.onSeat(c, id(c), func(x *act, k *Seat) error {
			if !sits(c, x.p, k) && !leads(c, x.p) {
				return notYours
			}
			h, ok := amount(c.F("hours"))
			if !ok || h == 0 || h > 2400 {
				return userErr("Write the hours as a number between 0.01 and 24.")
			}
			day := c.F("day")
			if day == "" {
				day = dayOf(s.now())
			}
			if !validDay(day) || day > dayOf(s.now()+86400) {
				return userErr("Choose a day that is not in the future.")
			}
			was := x.Int("SELECT COALESCE(SUM(minutes),0) FROM hours WHERE seat_id=?", k.I("id"))
			m := (h*60 + 50) / 100
			if _, err := x.Insert("hours", Row{"project_id": x.pid(), "seat_id": k.I("id"), "user_id": c.UID(), "minutes": max(1, m), "day": day, "note": line(c.F("note"), 300), "created_at": s.now()}); err != nil {
				return err
			}
			if top := k.I("max_minutes"); top > 0 && was <= top && was+m > top {
				x.later(func() {
					a.Notify(x.p.I("user_id"), "The planned hours of “"+short(k.S("name"))+"” in “"+short(x.p.S("title"))+"” are used up", fmt.Sprintf("/app/projects/%d/costs", x.pid()))
				})
				return x.log(k.I("id"), "went over the planned hours", "")
			}
			return nil
		})
		return s.back(c, s.from(c, seatHref(id(c))), "Noted.", err)
	})
	a.Member("POST /app/hours/{id}/delete", "editor", func(c *ctx) error {
		h, err := a.DB.One("SELECT * FROM hours WHERE id=?", id(c))
		if err != nil {
			return err
		}
		err = s.write(c, h.I("project_id"), func(x *act) error {
			if h.I("user_id") != c.UID() && !leads(c, x.p) {
				return userErr("These hours belong to somebody else.")
			}
			return x.Run("DELETE FROM hours WHERE id=? AND project_id=?", h.I("id"), x.pid())
		})
		return s.back(c, fmt.Sprintf("/app/projects/%d/costs", h.I("project_id")), "Removed.", err)
	})
}

// back answers a form. A refusal keeps its list for the next page.
func (s *service) back(c *ctx, to, msg string, err error) error {
	if err == nil {
		return c.Go(to, msg)
	}
	if r := (refusal{}); errors.As(err, &r) || asUser(err) {
		return c.Fail(to, fits(err.Error()))
	}
	return err
}

// fits shortens a message so that a browser still accepts it as a cookie.
func fits(s string) string {
	for n := 900; ; n = n * 3 / 4 {
		if t := platform.Trunc(n, s); len(url.QueryEscape(t)) < 3400 {
			return t
		}
	}
}

// from is the page a form came from, if it is one of this product.
func (s *service) from(c *ctx, or string) string {
	b := c.F("back")
	if strings.HasPrefix(b, "/app/") && !strings.ContainsAny(b, "\\\r\n") && !strings.HasPrefix(b, "//") {
		return b
	}
	return or
}
