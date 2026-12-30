package app

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

// Sheaf is one document of a project, ready to be written into a file.
type Sheaf struct {
	Seat  *Seat
	Paper Paper
	Foot  string
	File  string
	Ends  []Entry
}

// sheaves reads all documents of a project. Signed documents are taken as they were signed, others as they are.
func (s *service) sheaves(p Row) ([]*Seat, []Sheaf, error) {
	ss, err := seatsOf(s.a.DB, p.I("id"))
	if err != nil {
		return nil, nil, err
	}
	out := []Sheaf{}
	for i, k := range ss {
		sh := Sheaf{Seat: k, File: fmt.Sprintf("%02d-%s.md", i+1, fileName(k.S("doc"), "document"))}
		if k.I("version") > 0 {
			v, intro, es, err := signedOf(s.a.DB, k)
			if err != nil {
				return nil, nil, err
			}
			sh.Paper = Paper{k.S("doc"), intro, grouped(k, es)}
			sh.Foot = fmt.Sprintf("Version %d, signed by %s on %s. SHA-256 %s", v.I("n"), v.S("signer"), sayDay(dayOf(v.I("created_at"))), v.S("hash"))
			if k.S("status") == writing {
				sh.Foot += ". A newer version is being written."
			}
		} else {
			es, err := entriesOf(s.a.DB, p.I("id"), k.I("id"))
			if err != nil {
				return nil, nil, err
			}
			sh.Paper, sh.Foot = Paper{k.S("doc"), k.S("intro"), grouped(k, es)}, "Not signed yet."
		}
		out = append(out, sh)
	}
	return ss, out, nil
}

func csvOf(rows [][]string) []byte {
	b := &bytes.Buffer{}
	w := csv.NewWriter(b)
	for i, r := range rows {
		if i > 0 {
			r = safeRow(r...)
		}
		_ = w.Write(r)
	}
	w.Flush()
	return b.Bytes()
}

func (s *service) folderText(p Row, ss []*Seat, shs []Sheaf) string {
	b := &strings.Builder{}
	kinds := kindsOf(ss)
	fmt.Fprintf(b, "# %s\n\n%s\n\n", p.S("title"), p.S("idea"))
	for _, sh := range shs {
		b.WriteString(WritePaper(sh.Paper, kinds))
		fmt.Fprintf(b, "\n%s\n\n", sh.Foot)
	}
	return b.String()
}

const folderStyle = `body{font:16px/1.55 "Segoe UI",system-ui,sans-serif;color:#1d2747;max-width:820px;margin:40px auto;padding:0 20px}h1{font-size:2.1rem;line-height:1.15}h2{font-size:1.5rem;margin-top:2.4em;border-bottom:2px dashed #c9811d;padding-bottom:.25em}h3{font-size:1.08rem;margin:1.6em 0 .3em}h4{margin:.5em 0 0;font-size:.9rem;color:#54608a}p,li{overflow-wrap:anywhere}p{margin:.3em 0}ul{margin:.2em 0 .4em;padding-left:1.2em}footer{color:#54608a;font-size:.85rem;margin-top:1.4em;overflow-wrap:anywhere}a{color:#26355d}article:target{background:#fdf2dd}nav ol{padding-left:1.2em}@media print{h2{break-before:page}}`

func (s *service) folderPage(p Row, ss []*Seat, shs []Sheaf) string {
	b := &strings.Builder{}
	kinds := kindsOf(ss)
	esc := html.EscapeString
	fmt.Fprintf(b, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title><style>%s</style></head><body><h1 dir=\"auto\">%s</h1><p dir=\"auto\">%s</p><nav><ol>", esc(p.S("title")), folderStyle, esc(p.S("title")), strings.ReplaceAll(esc(p.S("idea")), "\n", "<br>"))
	for _, sh := range shs {
		fmt.Fprintf(b, "<li><a href=\"#%s\">%s</a></li>", esc(fileName(sh.Paper.Title, "document")), esc(sh.Paper.Title))
	}
	b.WriteString("</ol></nav>\n")
	for _, sh := range shs {
		htmlPaper(b, sh.Paper, kinds, sh.Foot)
	}
	b.WriteString("</body></html>\n")
	return b.String()
}

// taskRows lists the tasks of all plans with their calculated times.
func (s *service) taskRows(p Row, ss []*Seat) ([][]string, error) {
	out := [][]string{{"number", "title", "text", "effort_days", "waits_for", "from", "earliest_start", "earliest_end", "can_slip_days", "critical", "state"}}
	for _, k := range ss {
		es, err := entriesOf(s.a.DB, p.I("id"), k.I("id"))
		if err != nil {
			return nil, err
		}
		ts := []Entry{}
		for _, e := range es {
			if k.shape(e.Letter).Kind == kTask {
				ts = append(ts, e)
			}
		}
		if len(ts) == 0 {
			continue
		}
		steps, end, circle := Plan(ts)
		days := s.workdays(p.I("workspace_id"), p.S("start_on"), int(end/100)+2)
		say := func(at int64, last bool) string {
			i := at / 100
			if last && at%100 == 0 && at > 0 {
				i--
			}
			if int(i) < len(days) {
				return days[i]
			}
			return fmt.Sprintf("day %d", i+1)
		}
		for i, e := range ts {
			st := steps[i]
			r := []string{e.No(), e.Title, e.Body, hundredths(e.Effort), strings.Join(st.After, " "), strings.Join(e.Links, " ")}
			if circle == nil {
				crit := "no"
				if st.Critical {
					crit = "yes"
				}
				r = append(r, say(st.Early, false), say(st.EarlyE, true), hundredths(st.Free), crit)
			} else {
				r = append(r, "", "", "", "")
			}
			state := e.State
			if state == "" {
				state = "open"
			}
			out = append(out, append(r, state))
		}
	}
	return out, nil
}

func (s *service) signatures(p Row) ([][]string, error) {
	vs, err := s.a.DB.All("SELECT v.*,k.doc FROM versions v JOIN seats k ON k.id=v.seat_id WHERE v.project_id=? ORDER BY v.id", p.I("id"))
	if err != nil {
		return nil, err
	}
	out := [][]string{{"document", "version", "signed_by", "signed_at", "rests_on", "confirmed", "note", "sha256"}}
	for _, v := range vs {
		out = append(out, []string{v.S("doc"), v.S("n"), v.S("signer"), time.Unix(v.I("created_at"), 0).UTC().Format(time.RFC3339), v.S("rests"), v.S("confirmed"), v.S("note"), v.S("hash")})
	}
	return out, nil
}

func (s *service) matrixRows(p Row) ([][]string, error) {
	_, _, cols, rows, _, err := s.matrixOf(p, "")
	if err != nil {
		return nil, err
	}
	head := []string{"number", "title"}
	for _, h := range cols {
		head = append(head, h.Letter+" "+h.Name)
	}
	out := [][]string{head}
	for _, l := range rows {
		r := []string{l.E.No(), l.E.Title}
		for _, c := range l.Cells {
			ns := []string{}
			for _, m := range c.Nos {
				ns = append(ns, m.No)
			}
			t := strings.Join(ns, " ")
			if c.More > 0 {
				t += fmt.Sprintf(" and %d more", c.More)
			}
			r = append(r, t)
		}
		out = append(out, r)
	}
	return out, nil
}

// folder packs everything of a project into one file.
func (s *service) folder(p Row) ([]byte, error) {
	ss, shs, err := s.sheaves(p)
	if err != nil {
		return nil, err
	}
	tasks, err := s.taskRows(p, ss)
	if err != nil {
		return nil, err
	}
	sig, err := s.signatures(p)
	if err != nil {
		return nil, err
	}
	mx, err := s.matrixRows(p)
	if err != nil {
		return nil, err
	}
	ds, err := s.drawings(p)
	if err != nil {
		return nil, err
	}
	b := &bytes.Buffer{}
	z := zip.NewWriter(b)
	at := time.Unix(s.now(), 0).UTC()
	put := func(name string, body []byte) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: at})
		if err == nil {
			_, err = w.Write(body)
		}
		return err
	}
	idx := &strings.Builder{}
	fmt.Fprintf(idx, "# %s\n\n%s\n\n", p.S("title"), p.S("idea"))
	for _, sh := range shs {
		fmt.Fprintf(idx, "- [%s](%s): %s\n", sh.Paper.Title, sh.File, sh.Foot)
	}
	fmt.Fprintf(idx, "\nThe whole folder on one page: [folder.html](folder.html). Written on %s.\n", sayDay(dayOf(s.now())))
	files := []struct {
		name string
		body []byte
	}{{"README.md", []byte(idx.String())}, {"folder.html", []byte(s.folderPage(p, ss, shs))}, {"tasks.csv", csvOf(tasks)}, {"signatures.csv", csvOf(sig)}, {"matrix.csv", csvOf(mx)}}
	for _, f := range files {
		if err := put(f.name, f.body); err != nil {
			return nil, err
		}
	}
	kinds := kindsOf(ss)
	for _, sh := range shs {
		if err := put(sh.File, []byte(WritePaper(sh.Paper, kinds)+"\n"+sh.Foot+"\n")); err != nil {
			return nil, err
		}
	}
	for _, d := range ds {
		if err := put("drawings/"+d.Key+".svg", []byte(d.SVG)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

var plainName = regexp.MustCompile(`[^a-z0-9-]+`)

// send answers with a file. The name in the header is plain, so nothing in a title can change the header.
func send(c *ctx, p Row, ext, kind string, body []byte, inline bool) error {
	n := strings.Trim(plainName.ReplaceAllString(fileName(p.S("title"), "project"), ""), "-")
	if n == "" {
		n = "project-" + p.S("id")
	}
	how := "attachment"
	if inline {
		how = "inline"
	}
	h := c.W.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s%s"`, how, n, ext))
	h.Set("X-Content-Type-Options", "nosniff")
	_, err := c.W.Write(body)
	return err
}

func (s *service) exportRoutes() {
	get := func(path string, fn func(*ctx, Row) error) {
		s.a.Member("GET /app/projects/{id}/"+path, "viewer", func(c *ctx) error {
			p, err := projectOf(s.a.DB, c, c.ID("id"))
			if err != nil {
				return err
			}
			return fn(c, p)
		})
	}
	get("folder.zip", func(c *ctx, p Row) error {
		b, err := s.folder(p)
		if err != nil {
			return err
		}
		return send(c, p, ".zip", "application/zip", b, false)
	})
	get("folder.md", func(c *ctx, p Row) error {
		ss, shs, err := s.sheaves(p)
		if err != nil {
			return err
		}
		return send(c, p, ".md", "text/markdown; charset=utf-8", []byte(s.folderText(p, ss, shs)), false)
	})
	get("folder.html", func(c *ctx, p Row) error {
		ss, shs, err := s.sheaves(p)
		if err != nil {
			return err
		}
		return send(c, p, ".html", "text/html; charset=utf-8", []byte(s.folderPage(p, ss, shs)), false)
	})
	get("tasks.csv", func(c *ctx, p Row) error {
		ss, err := seatsOf(s.a.DB, p.I("id"))
		if err != nil {
			return err
		}
		rows, err := s.taskRows(p, ss)
		if err != nil {
			return err
		}
		return send(c, p, "-tasks.csv", "text/csv; charset=utf-8", csvOf(rows), false)
	})
	get("matrix.csv", func(c *ctx, p Row) error {
		rows, err := s.matrixRows(p)
		if err != nil {
			return err
		}
		return send(c, p, "-matrix.csv", "text/csv; charset=utf-8", csvOf(rows), false)
	})
	get("drawings/{key}", func(c *ctx, p Row) error {
		ds, err := s.drawings(p)
		if err != nil {
			return err
		}
		for _, d := range ds {
			if d.Key+".svg" == c.R.PathValue("key") {
				return send(c, p, "-"+d.Key+".svg", "image/svg+xml", []byte(d.SVG), false)
			}
		}
		return c.Fail(pageHref(p.I("id"), "drawings"), "This drawing does not exist any more.")
	})
	s.a.Member("GET /app/seats/{id}/document.md", "viewer", func(c *ctx) error {
		p, ss, k, err := s.seatAnd(c, c.ID("id"))
		if err != nil {
			return err
		}
		es, err := entriesOf(s.a.DB, p.I("id"), k.I("id"))
		if err != nil {
			return err
		}
		return send(c, Row{"title": k.S("doc"), "id": k.S("id")}, ".md", "text/markdown; charset=utf-8", []byte(WritePaper(Paper{k.S("doc"), k.S("intro"), grouped(k, es)}, kindsOf(ss))), false)
	})
}
