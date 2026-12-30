package app

import (
	"encoding/json"
	"fmt"
	"strings"
)

// body reads a JSON object. Lists of texts become lines.
func body(c *ctx) (func(string) string, error) {
	in := map[string]any{}
	if json.NewDecoder(c.R.Body).Decode(&in) != nil {
		return nil, userErr("Send a JSON object.")
	}
	return func(k string) string {
		switch v := in[k].(type) {
		case []any:
			return text(v, 20000)
		case string, float64:
			return text(v, 60000)
		case bool:
			if v {
				return "1"
			}
		}
		return ""
	}, nil
}

func apiEntry(k *Seat, e Entry) Row {
	h := k.shape(e.Letter)
	o := Row{"id": e.ID, "number": e.No(), "sort": h.Name, "kind": h.Kind, "title": e.Title, "text": e.Body, "from": append([]string{}, e.Links...)}
	if kindOf(h.Kind).Lines != "" {
		o["lines"] = lines(e.Lines)
	}
	if h.Kind == kTask {
		o["effort_days"] = float64(e.Effort) / 100
		o["lines"] = refsIn(kTask, e.Lines)
	}
	if h.Kind == kTask || h.Kind == kCheck {
		o["state"] = e.State
		if e.State == "" {
			o["state"] = "open"
		}
	}
	return o
}

func apiProject(p Row) Row {
	return Row{"id": p.I("id"), "title": p.S("title"), "idea": p.S("idea"), "procedure": p.S("procedure"), "status": p.S("status"), "verdict": p.S("verdict"), "start_on": p.S("start_on"), "created_at": p.I("created_at")}
}

func (s *service) apiRoutes() {
	a := s.a
	a.API("GET /api/v1/projects", "viewer", func(c *ctx) error {
		pg := max(1, (Row{"n": c.F("page")}).I("n"))
		ps, err := a.DB.All("SELECT * FROM projects WHERE workspace_id=? ORDER BY id DESC LIMIT 100 OFFSET ?", c.WSID(), (pg-1)*100)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, p := range ps {
			out = append(out, apiProject(p))
		}
		return c.JSON(200, Row{"data": out, "page": pg})
	})
	a.API("POST /api/v1/projects", "editor", func(c *ctx) error {
		get, err := body(c)
		if err != nil {
			return err
		}
		pr, err := a.DB.One("SELECT * FROM procedures WHERE workspace_id=? AND name=? ORDER BY id LIMIT 1", c.WSID(), get("procedure"))
		if err != nil {
			return err
		}
		if pr == nil {
			return userErr("There is no procedure with this name.")
		}
		id, err := s.create(c.WSID(), c.UID(), c.WS, Beginning{Title: get("title"), Idea: get("idea"), Procedure: pr.S("name"), Start: get("start_on"), Stations: stationsOf(pr), Apart: get("apart") != "", First: c.UID()})
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"id": id, "status": "active"})
	})
	a.API("GET /api/v1/projects/{id}", "viewer", func(c *ctx) error {
		p, err := projectOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		ss, err := seatsOf(a.DB, p.I("id"))
		if err != nil {
			return err
		}
		names := s.names(c.WSID())
		m, q, _ := s.signs(p.I("id"))
		docs := []Row{}
		for _, k := range ss {
			id := k.I("id")
			docs = append(docs, Row{"id": id, "document": k.S("doc"), "seat": k.S("name"), "holder": names[k.I("holder")], "writes": k.S("sits"), "status": stateOf(k), "version": k.I("version"), "needs": k.Needs, "open_questions": q[id], "maybe_out_of_date": m[id]})
		}
		o := apiProject(p)
		o["documents"] = docs
		return c.JSON(200, o)
	})
	a.API("GET /api/v1/documents/{id}", "viewer", func(c *ctx) error {
		_, ss, k, err := s.seatAnd(c, c.ID("id"))
		if err != nil {
			return err
		}
		intro, es := k.S("intro"), []Entry(nil)
		o := Row{"id": k.I("id"), "project": k.I("project_id"), "document": k.S("doc"), "status": stateOf(k), "version": k.I("version")}
		if c.F("signed") != "" {
			v, i, x, err := signedOf(a.DB, k)
			if err != nil {
				return err
			}
			if v == nil {
				return c.JSON(409, Row{"error": "This document has not been signed yet."})
			}
			intro, es = i, x
			o["signed_by"], o["signed_at"], o["sha256"] = v.S("signer"), v.I("created_at"), v.S("hash")
		} else if es, err = entriesOf(a.DB, k.I("project_id"), k.I("id")); err != nil {
			return err
		}
		list := []Row{}
		for _, e := range grouped(k, es) {
			list = append(list, apiEntry(k, e))
		}
		o["opening"], o["entries"] = intro, list
		if c.F("signed") == "" && k.S("status") == writing {
			sh, err := sheetOf(a.DB, ss, k)
			if err != nil {
				return err
			}
			miss := []string{}
			for _, f := range Check(sh, k.Checks) {
				if !f.OK && !f.Person {
					miss = append(miss, f.Text+": "+strings.Join(f.Why, " "))
				}
			}
			o["missing"] = miss
		}
		return c.JSON(200, o)
	})
	a.API("POST /api/v1/documents/{id}/entries", "editor", func(c *ctx) error {
		get, err := body(c)
		if err != nil {
			return err
		}
		var e Entry
		err = s.open(c, c.ID("id"), func(x *act, k *Seat) error {
			l := strings.ToUpper(get("letter"))
			if l == "" && len(k.Holds) == 1 {
				l = k.Holds[0].Letter
			}
			var err error
			e, err = x.form(k, l, func(f string) string {
				return get(map[string]string{"title": "title", "body": "text", "lines": "lines", "effort": "effort_days", "links": "from"}[f])
			})
			if err != nil {
				return err
			}
			if err = x.circleAfter(k, e); err != nil {
				return err
			}
			if e, err = x.add(k, e, "person"); err != nil {
				return err
			}
			return x.set(k, true, Row{})
		})
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"id": e.ID, "number": e.No()})
	})
	a.API("POST /api/v1/projects/{id}/results", "editor", func(c *ctx) error {
		get, err := body(c)
		if err != nil {
			return err
		}
		no := strings.ToUpper(get("number"))
		m := noForm.FindStringSubmatch(no)
		if m == nil {
			return userErr("Send the number of a task or a case, for example Q3.")
		}
		st := get("state")
		if st == "open" {
			st = ""
		}
		err = s.write(c, c.ID("id"), func(x *act) error {
			id := x.Int("SELECT id FROM entries WHERE project_id=? AND letter=? AND n=? AND live=1", x.pid(), m[1], m[2])
			if id == 0 {
				return userErr(fmt.Sprintf("There is no %s in this project.", no))
			}
			k, e, err := x.entry(id)
			if err != nil {
				return err
			}
			return x.result(k, e, st, get("note"))
		})
		if err != nil {
			return err
		}
		if st == "" {
			st = "open"
		}
		return c.JSON(200, Row{"number": no, "state": st})
	})
}
