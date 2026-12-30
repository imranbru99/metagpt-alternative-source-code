package app

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

func readAll(r io.Reader, most int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, most+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > most {
		return "", userErr(fmt.Sprintf("The file is larger than %d MB.", most>>20))
	}
	return string(b), nil
}

// grouped puts the entries of a document into the order of its sorts.
func grouped(s *Seat, es []Entry) []Entry {
	out := slices.Clone(es)
	at := func(l string) int { return slices.IndexFunc(s.Holds, func(h Shape) bool { return h.Letter == l }) }
	slices.SortStableFunc(out, func(a, b Entry) int { return at(a.Letter) - at(b.Letter) })
	return out
}

// seatAnd loads a seat with its project for reading.
func (s *service) seatAnd(c *ctx, id int64) (Row, []*Seat, *Seat, error) {
	p, err := projectOf(s.a.DB, c, s.projectOfSeat(id))
	if err != nil {
		return nil, nil, nil, err
	}
	ss, err := seatsOf(s.a.DB, p.I("id"))
	if err != nil {
		return nil, nil, nil, err
	}
	k := byID(ss, id)
	if k == nil {
		return nil, nil, nil, platform.ErrNotFound
	}
	return p, ss, k, nil
}

// Item is an entry as a page shows it.
type Item struct {
	Entry
	Kind    Kind
	Name    string
	First   bool // the first of its sort on this page
	List    []string
	Doubts  []Row
	Remarks []Row
	Refs    []Ref
}

// Ref is a number with the page it belongs to.
type Ref struct {
	No, Title string
	ID        int64
}

const pageSize = 100

func (s *service) seatPage(c *ctx) error {
	p, ss, k, err := s.seatAnd(c, c.ID("id"))
	if err != nil {
		return err
	}
	db, id := s.a.DB, k.I("id")
	names := s.names(c.WSID())
	es, err := entriesOf(db, p.I("id"), id)
	if err != nil {
		return err
	}
	es = grouped(k, es)
	before, err := beforeOf(db, ss, k)
	if err != nil {
		return err
	}
	title := map[string]Entry{}
	for _, e := range before {
		title[e.No()] = e
	}
	ds, err := db.All("SELECT d.*,e.letter||e.n AS here,e.title,f.doc AS cause_doc FROM doubts d JOIN seats f ON f.id=d.cause_seat LEFT JOIN entries e ON e.id=d.entry_id WHERE d.seat_id=? AND d.status='open' ORDER BY d.id LIMIT 200", id)
	if err != nil {
		return err
	}
	loose, on := []Row{}, map[int64][]Row{}
	for _, d := range ds {
		d["pieces"] = Compare(d.S("was"), d.S("now"))
		if e := d.I("entry_id"); e > 0 {
			on[e] = append(on[e], d)
		} else {
			loose = append(loose, d)
		}
	}
	rs, err := db.All("SELECT r.*,e.letter||e.n AS here,f.doc AS asker FROM remarks r LEFT JOIN entries e ON e.id=r.entry_id LEFT JOIN seats f ON f.id=r.asked_from WHERE r.seat_id=? ORDER BY r.id DESC LIMIT 300", id)
	if err != nil {
		return err
	}
	open, talk, about := []Row{}, []Row{}, map[int64][]Row{}
	for _, r := range rs {
		if r.S("kind") == "question" && r.S("status") == "open" {
			open = append(open, r)
		} else if r.I("entry_id") == 0 {
			talk = append(talk, r)
		}
		if e := r.I("entry_id"); e > 0 {
			about[e] = append(about[e], r)
		}
	}
	q := strings.ToLower(c.F("q"))
	if q != "" {
		es = slices.DeleteFunc(es, func(e Entry) bool {
			return !strings.EqualFold(e.No(), q) && !strings.Contains(strings.ToLower(e.Title+"\n"+e.Body+"\n"+e.Lines), q)
		})
	}
	pg, n := max(1, (Row{"n": c.F("page")}).I("n")), int64(len(es))
	lo, hi := min(n, (pg-1)*pageSize), min(n, pg*pageSize)
	items, last := []Item{}, ""
	for _, e := range es[lo:hi] {
		h := k.shape(e.Letter)
		it := Item{Entry: e, Kind: kindOf(h.Kind), Name: h.Name, First: e.Letter != last, List: lines(e.Lines), Doubts: on[e.ID], Remarks: about[e.ID]}
		last = e.Letter
		for _, l := range e.Links {
			it.Refs = append(it.Refs, Ref{l, title[l].Title, title[l].ID})
		}
		items = append(items, it)
	}
	needs := []Row{}
	for _, x := range k.Needs {
		if o := byID(ss, x); o != nil {
			b := db.Int("SELECT version FROM bases WHERE seat_id=? AND need_id=?", id, x)
			needs = append(needs, Row{"K": o, "Base": b, "State": stateOf(o)})
		}
	}
	d := Row{"Title": k.S("doc"), "K": k, "State": stateOf(k), "Names": names, "Chain": chainOf(ss, names, nil, nil, nil), "Needs": needs, "Items": items, "Total": n, "Page": pg, "Prev": pg - 1, "Next": pg + 1, "More": hi < n, "Q": c.F("q"),
		"Loose": loose, "Open": open, "Talk": talk, "Sits": sits(c, p, k), "Marks": len(ds), "Today": dayOf(s.now())}
	d["Mine"] = sits(c, p, k) && p.S("status") == "active"
	d["Writes"] = d["Mine"].(bool) && k.S("status") == writing
	d["Free"] = k.S("sits") != "model" && k.I("holder") == 0
	d["Holder"] = names[k.I("holder")]
	if k.S("status") == writing {
		sh, err := sheetOf(db, ss, k)
		if err != nil {
			return err
		}
		fs := Check(sh, k.Checks)
		miss, said := 0, []Finding{}
		for _, f := range fs {
			if f.Person {
				said = append(said, f)
			} else if !f.OK {
				miss++
			}
		}
		d["Findings"], d["Missing"], d["Said"] = fs, miss, said
		if k.I("version") > 0 {
			_, _, old, err := signedOf(db, k)
			if err != nil {
				return err
			}
			ch := Differences(old, sh.Own)
			d["Changes"] = ch
			d["Wake"], err = s.wakes(ss, k, ch)
			if err != nil {
				return err
			}
		}
	} else {
		fs := []Finding{}
		for _, t := range k.Checks {
			r := ReadRule(t)
			fs = append(fs, Finding{Text: r.Text, Person: r.Verb == ""})
		}
		d["Rules"] = fs
	}
	vs, err := db.All("SELECT id,n,hash,signer,confirmed,rests,note,created_at FROM versions WHERE seat_id=? ORDER BY n DESC LIMIT 100", id)
	if err != nil {
		return err
	}
	d["Versions"] = vs
	dr, err := db.All("SELECT * FROM drafts WHERE seat_id=? AND status IN ('waiting','late','unreadable') ORDER BY status='waiting' DESC,id DESC LIMIT 5", id)
	if err != nil {
		return err
	}
	now := map[string]Entry{}
	all, err := entriesOf(db, p.I("id"), id)
	if err != nil {
		return err
	}
	for _, e := range all {
		now[e.No()] = e
	}
	for _, r := range dr {
		if r.S("status") == "unreadable" {
			t := ""
			_ = json.Unmarshal([]byte(r.S("body")), &t)
			r["raw"] = t
			continue
		}
		x := Draft{}
		_ = json.Unmarshal([]byte(r.S("body")), &x)
		type prop struct {
			Proposal
			Name   string
			List   []string
			Days   string
			Pieces []Piece
			I      int
		}
		ps := []prop{}
		for i, y := range x.Entries {
			o := prop{Proposal: y, Name: k.shape(y.Letter).Name, List: lines(y.Lines), I: i}
			if y.Effort > 0 {
				o.Days = hundredths(y.Effort)
			}
			if e, ok := now[y.Replaces]; ok {
				o.Pieces = Compare(e.say(), Entry{Title: y.Title, Body: y.Body, Lines: y.Lines, Effort: y.Effort}.say())
			}
			ps = append(ps, o)
		}
		r["props"], r["asks"], r["left"] = ps, x.Questions, x.Left
	}
	d["Drafts"] = dr
	j, err := db.One("SELECT * FROM jobs WHERE seat_id=? ORDER BY id DESC LIMIT 1", id)
	if err != nil {
		return err
	}
	d["Job"] = j
	d["CanAsk"] = d["Writes"].(bool) && k.S("sits") != "person" && p.B("use_model")
	return s.page(c, "seat", p, "", d)
}

// Wake says how many places of a later document a new version would mark.
type Wake struct {
	Doc  string
	Nos  []string
	More int
	New  int // entries nobody refers to yet
}

// wakes tells before the signature what it will set in motion.
func (s *service) wakes(ss []*Seat, k *Seat, ch []Change) ([]Wake, error) {
	out := []Wake{}
	if len(ch) == 0 {
		return out, nil
	}
	hit, fresh := map[string]bool{}, 0
	for _, c := range ch {
		if c.What == "added" {
			fresh++
		} else {
			hit[c.No] = true
		}
	}
	for _, d := range ss {
		if !slices.Contains(d.Needs, k.I("id")) || d.S("status") == waiting || d.S("status") == ready {
			continue
		}
		es, err := entriesOf(s.a.DB, d.I("project_id"), d.I("id"))
		if err != nil {
			return nil, err
		}
		w := Wake{Doc: d.S("doc"), New: fresh}
		for _, e := range es {
			if slices.ContainsFunc(e.Links, func(l string) bool { return hit[l] }) {
				if len(w.Nos) < 15 {
					w.Nos = append(w.Nos, e.No())
				} else {
					w.More++
				}
			}
		}
		if len(w.Nos) > 0 || w.New > 0 {
			out = append(out, w)
		}
	}
	return out, nil
}

func (s *service) versionPage(c *ctx) error {
	p, _, k, err := s.seatAnd(c, c.ID("id"))
	if err != nil {
		return err
	}
	v, err := s.a.DB.One("SELECT * FROM versions WHERE seat_id=? AND n=?", k.I("id"), (Row{"n": c.F("v")}).I("n"))
	if err != nil {
		return err
	}
	if v == nil {
		return platform.ErrNotFound
	}
	intro, es := unpack(v.S("body"))
	items, last := []Item{}, ""
	for _, e := range grouped(k, es) {
		h := k.shape(e.Letter)
		items = append(items, Item{Entry: e, Kind: kindOf(h.Kind), Name: h.Name, First: e.Letter != last, List: lines(e.Lines)})
		last = e.Letter
	}
	said, rests := []string{}, map[string]int64{}
	_ = json.Unmarshal([]byte(v.S("confirmed")), &said)
	_ = json.Unmarshal([]byte(v.S("rests")), &rests)
	_, hash := hashOf(intro, es)
	return s.page(c, "version", p, "", Row{"Title": fmt.Sprintf("%s, version %d", k.S("doc"), v.I("n")), "K": k, "V": v, "Intro": intro, "Items": items, "Said": said, "Rests": rests, "Whole": hash == v.S("hash")})
}

func (s *service) comparePage(c *ctx) error {
	p, _, k, err := s.seatAnd(c, c.ID("id"))
	if err != nil {
		return err
	}
	vs, err := s.a.DB.All("SELECT n,signer,created_at FROM versions WHERE seat_id=? ORDER BY n DESC", k.I("id"))
	if err != nil {
		return err
	}
	top := k.I("version")
	from, to := (Row{"n": c.F("from")}).I("n"), c.F("to")
	if to == "" {
		to = fmt.Sprint(top)
		if k.S("status") == writing {
			to = "now"
		}
	}
	if from == 0 {
		from = max(1, top-1)
		if to == "now" {
			from = max(1, top)
		}
	}
	read := func(n int64) (string, []Entry, error) {
		v, err := s.a.DB.One("SELECT body FROM versions WHERE seat_id=? AND n=?", k.I("id"), n)
		if err != nil {
			return "", nil, err
		}
		if v == nil {
			return "", nil, platform.ErrNotFound
		}
		i, es := unpack(v.S("body"))
		return i, es, nil
	}
	if top == 0 {
		return c.Fail(seatHref(k.I("id")), "There is nothing to compare before the first signature.")
	}
	i1, a, err := read(from)
	if err != nil {
		return err
	}
	i2, b := k.S("intro"), []Entry(nil)
	if to == "now" {
		b, err = entriesOf(s.a.DB, p.I("id"), k.I("id"))
	} else {
		i2, b, err = read((Row{"n": to}).I("n"))
	}
	if err != nil {
		return err
	}
	type diff struct {
		Change
		Pieces []Piece
	}
	out := []diff{}
	if i1 != i2 {
		out = append(out, diff{Change{"", "changed", 0, i1, i2}, Compare(i1, i2)})
	}
	ch := Differences(a, b)
	for i, x := range ch {
		if i == 300 {
			break
		}
		out = append(out, diff{x, Compare(x.Was, x.Now)})
	}
	return s.page(c, "compare", p, "", Row{"Title": k.S("doc") + ": what changed", "K": k, "Versions": vs, "From": from, "To": to, "Diffs": out, "Count": len(ch)})
}

func (s *service) introForm(c *ctx, mine string, code int, bad string) error {
	p, _, k, err := s.seatAnd(c, c.ID("id"))
	if err != nil {
		return err
	}
	t := k.S("intro")
	d := Row{"Title": k.S("doc") + ": opening text", "K": k, "Text": t, "Was": platform.Hash(t), "Bad": bad}
	if code != 200 {
		d["Text"], d["Theirs"] = mine, t
		c.W.WriteHeader(code)
	}
	return s.page(c, "intro", p, "", d)
}

func (s *service) entryPage(c *ctx) error {
	id := c.ID("id")
	p, err := projectOf(s.a.DB, c, s.projectOfEntry(id))
	if err != nil {
		return err
	}
	ss, err := seatsOf(s.a.DB, p.I("id"))
	if err != nil {
		return err
	}
	all, err := entriesOf(s.a.DB, p.I("id"), 0)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		r, err := s.a.DB.One("SELECT * FROM entries WHERE id=?", id)
		if err != nil {
			return err
		}
		return c.Fail(seatHref(r.I("seat_id")), r.S("letter")+r.S("n")+" was removed. Older versions of the document still show it.")
	}
	e := all[i]
	k := byID(ss, e.Row.I("seat_id"))
	by, next := map[string]Entry{}, map[string][]Entry{}
	for _, x := range all {
		by[x.No()] = x
		for _, l := range x.Links {
			next[l] = append(next[l], x)
		}
	}
	type ring struct {
		Doc  string
		Refs []Ref
		More int
	}
	docs := func(list []Entry) []ring {
		out := []ring{}
		for _, d := range ss {
			r := ring{Doc: d.S("doc")}
			for _, x := range list {
				if x.Row.I("seat_id") != d.I("id") {
					continue
				}
				if len(r.Refs) == 40 {
					r.More++
					continue
				}
				r.Refs = append(r.Refs, Ref{x.No(), x.Title, x.ID})
			}
			if len(r.Refs) > 0 {
				out = append(out, r)
			}
		}
		return out
	}
	walk := func(step func(Entry) []Entry) []Entry {
		seen, out, queue := map[int64]bool{e.ID: true}, []Entry{}, []Entry{e}
		for len(queue) > 0 {
			x := queue[0]
			queue = queue[1:]
			for _, y := range step(x) {
				if !seen[y.ID] {
					seen[y.ID] = true
					out, queue = append(out, y), append(queue, y)
				}
			}
		}
		return out
	}
	up := walk(func(x Entry) []Entry {
		out := []Entry{}
		for _, l := range x.Links {
			if y, ok := by[l]; ok {
				out = append(out, y)
			}
		}
		return out
	})
	down := walk(func(x Entry) []Entry { return next[x.No()] })
	past := []Row{}
	vs, err := s.a.DB.All("SELECT n,signer,created_at,body FROM versions WHERE seat_id=? ORDER BY n", k.I("id"))
	if err != nil {
		return err
	}
	last := ""
	for _, v := range vs {
		_, es := unpack(v.S("body"))
		say := ""
		for _, x := range es {
			if x.ID == e.ID {
				say = x.say()
			}
		}
		if say != last {
			past = append(past, Row{"n": v.I("n"), "signer": v.S("signer"), "created_at": v.I("created_at"), "pieces": Compare(last, say), "gone": say == ""})
			last = say
		}
	}
	slices.Reverse(past)
	ds, err := s.a.DB.All("SELECT d.*,f.doc AS cause_doc FROM doubts d JOIN seats f ON f.id=d.cause_seat WHERE d.entry_id=? ORDER BY d.id DESC LIMIT 50", id)
	if err != nil {
		return err
	}
	for _, d := range ds {
		d["pieces"] = Compare(d.S("was"), d.S("now"))
	}
	rs, err := s.a.DB.All("SELECT r.*,f.doc AS asker FROM remarks r LEFT JOIN seats f ON f.id=r.asked_from WHERE r.entry_id=? ORDER BY r.id LIMIT 200", id)
	if err != nil {
		return err
	}
	h := k.shape(e.Letter)
	d := Row{"Title": e.No() + " " + e.Title, "K": k, "E": e, "Kind": kindOf(h.Kind), "Name": h.Name, "List": lines(e.Lines), "Days": hundredths(e.Effort), "Up": docs(up), "Down": docs(down), "Past": past, "Doubts": ds, "Remarks": rs, "Changed": len(vs) > 0 && last != e.say(), "Sits": sits(c, p, k)}
	d["Writes"] = sits(c, p, k) && k.S("status") == writing && p.S("status") == "active"
	return s.page(c, "entry", p, "", d)
}

func (s *service) entryForm(c *ctx, seat, entry int64, typed func(string) string, code int, bad string) error {
	p, ss, k, err := s.seatAnd(c, seat)
	if err != nil {
		return err
	}
	if !sits(c, p, k) || p.S("status") != "active" {
		return c.Fail(seatHref(seat), notYours.Error())
	}
	if k.S("status") != writing {
		return c.Fail(seatHref(seat), "This document is not open for writing.")
	}
	v := Row{"letter": c.F("letter")}
	if k.shape(v.S("letter")).Letter == "" {
		v["letter"] = k.Holds[0].Letter
	}
	d := Row{"Title": "New entry", "K": k, "Bad": bad, "Kinds": kindsOf(ss)}
	if entry > 0 {
		all, err := entriesOf(s.a.DB, p.I("id"), seat)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(e Entry) bool { return e.ID == entry })
		if i < 0 {
			return c.Fail(seatHref(seat), "This entry was removed.")
		}
		e := all[i]
		v = Row{"id": e.ID, "letter": e.Letter, "title": e.Title, "body": e.Body, "lines": e.Lines, "effort": hundredths(e.Effort), "links": strings.Join(e.Links, ", "), "rev": e.Row.I("rev")}
		d["E"], d["Title"] = e, e.No()+" "+e.Title
		if code == 409 {
			d["Theirs"] = e.say()
		}
		ds, err := s.a.DB.All("SELECT d.*,f.doc AS cause_doc FROM doubts d JOIN seats f ON f.id=d.cause_seat WHERE d.entry_id=? AND d.status='open' ORDER BY d.id", e.ID)
		if err != nil {
			return err
		}
		for _, x := range ds {
			x["pieces"] = Compare(x.S("was"), x.S("now"))
		}
		d["Doubts"] = ds
	}
	if typed != nil {
		for _, f := range []string{"title", "body", "lines", "effort", "links"} {
			v[f] = typed(f)
		}
		if entry == 0 && k.shape(typed("letter")).Letter != "" {
			v["letter"] = typed("letter")
		}
		if code == 422 && entry > 0 {
			v["rev"] = typed("rev")
		}
	} else if entry == 0 {
		v["links"] = strings.ToUpper(c.F("from"))
	}
	if code != 200 {
		c.W.WriteHeader(code)
	}
	before, err := beforeOf(s.a.DB, ss, k)
	if err != nil {
		return err
	}
	own, err := entriesOf(s.a.DB, p.I("id"), seat)
	if err != nil {
		return err
	}
	d["Before"], d["Many"] = before[:min(400, len(before))], len(before) > 400
	d["Own"] = own[:min(200, len(own))]
	d["V"], d["Shape"], d["Kind"] = v, k.shape(v.S("letter")), kindOf(k.shape(v.S("letter")).Kind)
	return s.page(c, "entryform", p, "", d)
}
