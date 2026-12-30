package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
	"github.com/imranbru99/metagpt-alternative-source-code/web"
)

type bench struct {
	t          *testing.T
	s          *service
	ws         int64
	ann, ben   int64
	clock      atomic.Int64
	calls      atomic.Int64
	mu         sync.Mutex
	reply      func(doc map[string]any) (int, string)
	last       map[string]any
	dir, url   string
	stop       context.CancelFunc
	annC, ben2 *ctx
}

func newBench(t *testing.T) *bench {
	b := &bench{t: t, dir: t.TempDir()}
	b.clock.Store(1772445600) // 2 March 2026, 10:00 UTC
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.calls.Add(1)
		var in struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&in)
		doc := map[string]any{}
		_ = json.Unmarshal([]byte(in.Messages[1].Content), &doc)
		b.mu.Lock()
		b.last = doc
		f := b.reply
		b.mu.Unlock()
		code, out := 200, `{"entries":[{"letter":"R","title":"Drafted","text":"t","lines":["p"],"from":["N1"]}]}`
		if f != nil {
			code, out = f(doc)
		}
		if code != 200 {
			http.Error(w, "secret detail sk-123", code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": out}}}, "usage": map[string]any{"total_tokens": 1000}})
	}))
	t.Cleanup(fake.Close)
	b.url = fake.URL
	b.open()
	t.Cleanup(func() { b.stop(); _ = b.s.a.DB.Close() })
	return b
}

func (b *bench) open() {
	a, err := platform.New(platform.Config{DataDir: b.dir, Secret: "x", LLMBase: b.url, LLMModel: "fake", BaseURL: "http://x"}, Brand, web.FS)
	if err != nil {
		b.t.Fatal(err)
	}
	bg, stop := context.WithCancel(context.Background())
	b.stop = stop
	b.s = newService(bg, a)
	b.s.now = b.clock.Load
	b.ok(b.s.prepare())
	if b.ws == 0 {
		b.ann, _ = a.CreateUser("Ann", "ann@x.test", "password-1", "user")
		b.ben, _ = a.CreateUser("Ben", "ben@x.test", "password-1", "user")
		b.ws, err = a.CreateWorkspace("W", b.ann)
		b.ok(err)
		b.ok(a.AddMember(b.ws, b.ben, "editor"))
	}
	b.annC, b.ben2 = b.person(b.ann, "owner"), b.person(b.ben, "editor")
}

func (b *bench) ok(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) refused(err error, part string) {
	b.t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		b.t.Fatalf("expected a refusal with %q, got %v", part, err)
	}
}

func (b *bench) person(id int64, role string) *ctx {
	u, _ := b.s.a.DB.One("SELECT * FROM users WHERE id=?", id)
	w, _ := b.s.a.DB.One("SELECT * FROM workspaces WHERE id=?", b.ws)
	return &ctx{App: b.s.a, User: u, WS: w, Role: role}
}

var three = []Station{
	{Name: "Client", Doc: "Need", Holds: []Shape{{"N", "Need", kText}}, Checks: []string{"At least 1 N"}},
	{Name: "Manager", Doc: "Requirements", Holds: []Shape{{"R", "Requirement", kPoints}}, Needs: []int{0}, Checks: []string{"Every N leads to an R"}},
	{Name: "Planner", Doc: "Plan", Holds: []Shape{{"T", "Task", kTask}}, Needs: []int{1}, Checks: []string{"Every R leads to a T"}},
}

// project begins one with Ann in every seat and returns the ids of the seats.
func (b *bench) project() (int64, []int64) {
	b.t.Helper()
	p, err := b.s.create(b.ws, b.ann, b.annC.WS, Beginning{Title: "P", Idea: "I", Procedure: "x", Stations: three, Model: true})
	b.ok(err)
	ids := []int64{}
	b.ok(b.s.do(b.annC, p, func(x *act) error {
		for _, k := range x.seats {
			ids = append(ids, k.I("id"))
			if err := x.place(k, b.ann, "person"); err != nil {
				return err
			}
		}
		return nil
	}))
	return p, ids
}

func (b *bench) on(c *ctx, seat int64, fn func(*act, *Seat) error) error {
	return b.s.onSeat(c, seat, fn)
}

func (b *bench) begin(seat int64) {
	b.t.Helper()
	b.ok(b.on(b.annC, seat, func(x *act, k *Seat) error { return x.begin(k) }))
}

func (b *bench) add(seat int64, letter, title, ls string, from ...string) string {
	b.t.Helper()
	no := ""
	b.ok(b.on(b.annC, seat, func(x *act, k *Seat) error {
		e, err := x.add(k, Entry{Letter: letter, Title: title, Lines: ls, Links: from, Effort: 100}, "person")
		no = e.No()
		if err != nil {
			return err
		}
		return x.set(k, true, Row{})
	}))
	return no
}

func (b *bench) sign(c *ctx, seat int64) error {
	return b.on(c, seat, func(x *act, k *Seat) error { return x.sign(k, k.I("rev"), nil, "") })
}

func (b *bench) row(q string, args ...any) Row {
	b.t.Helper()
	r, err := b.s.a.DB.One(q, args...)
	b.ok(err)
	return r
}

func (b *bench) seat(id int64) Row { return b.row("SELECT * FROM seats WHERE id=?", id) }

func (b *bench) edit(seat int64, no, title string) {
	b.t.Helper()
	b.ok(b.on(b.annC, seat, func(x *act, k *Seat) error {
		es, err := entriesOf(x, x.pid(), seat)
		if err != nil {
			return err
		}
		for _, e := range es {
			if e.No() == no {
				e.Title = title
				if err := x.save(k, e.ID, e.Row.I("rev"), e); err != nil {
					return err
				}
				return x.set(k, true, Row{})
			}
		}
		return platform.ErrNotFound
	}))
}

// signedChain brings all three documents to their first version.
func (b *bench) signedChain() (int64, []int64) {
	b.t.Helper()
	p, s := b.project()
	b.begin(s[0])
	b.add(s[0], "N", "one", "")
	b.add(s[0], "N", "two", "")
	b.ok(b.sign(b.annC, s[0]))
	b.begin(s[1])
	b.add(s[1], "R", "r one", "p", "N1")
	b.add(s[1], "R", "r two", "p", "N2")
	b.ok(b.sign(b.annC, s[1]))
	b.begin(s[2])
	b.add(s[2], "T", "t one", "", "R1")
	b.add(s[2], "T", "t two", "T1", "R2")
	b.ok(b.sign(b.annC, s[2]))
	return p, s
}

func (b *bench) reopen(seat int64) {
	b.t.Helper()
	b.ok(b.on(b.annC, seat, func(x *act, k *Seat) error { return x.reopen(k, "because") }))
}

func (b *bench) marks(seat int64) []Row {
	r, err := b.s.a.DB.All("SELECT d.*,e.letter||e.n AS here FROM doubts d LEFT JOIN entries e ON e.id=d.entry_id WHERE d.seat_id=? AND d.status='open' ORDER BY d.id", seat)
	b.ok(err)
	return r
}

func TestHandoverIsRefusedWithReasons(t *testing.T) {
	b := newBench(t)
	_, s := b.project()
	b.refused(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.begin(k) }), "cannot begin")
	b.begin(s[0])
	b.refused(b.sign(b.annC, s[0]), "It is empty")
	b.add(s[0], "N", "one", "")
	b.add(s[0], "N", "two", "")
	b.ok(b.sign(b.annC, s[0]))
	b.begin(s[1])
	b.add(s[1], "R", "r", "", "N1")
	b.refused(b.sign(b.annC, s[1]), "No R refers to N2")
	if b.seat(s[1]).S("status") != writing || b.seat(s[2]).S("status") != waiting {
		t.Fatal("a refused hand-over left traces")
	}
}

func TestChangeFindsItsWay(t *testing.T) {
	b := newBench(t)
	_, s := b.signedChain()
	b.reopen(s[0])
	if len(b.marks(s[1])) != 0 {
		t.Fatal("marked before anything was signed")
	}
	b.edit(s[0], "N1", "one, but bigger")
	n3 := b.add(s[0], "N", "three", "")
	b.ok(b.sign(b.annC, s[0]))
	m := b.marks(s[1])
	if len(m) != 2 || m[0].S("here") != "R1" || m[0].S("was") != "one" && !strings.HasPrefix(m[0].S("was"), "one\n") || m[1].I("entry_id") != 0 || m[1].S("cause") != n3 {
		t.Fatal(m)
	}
	if len(b.marks(s[2])) != 0 {
		t.Fatal("the plan was marked although the requirements have not changed")
	}
	// the same place changes again before anybody looked: one mark, from the first words to the last
	b.reopen(s[0])
	b.edit(s[0], "N1", "one, enormous")
	b.ok(b.sign(b.annC, s[0]))
	m = b.marks(s[1])
	if len(m) != 2 || !strings.HasPrefix(m[0].S("was"), "one") || strings.Contains(m[0].S("was"), "bigger") || !strings.HasPrefix(m[0].S("now"), "one, enormous") || m[0].I("to_v") != 3 {
		t.Fatal(m)
	}
	// and when it goes back to the old words, the mark goes too
	b.reopen(s[0])
	b.edit(s[0], "N1", "one")
	b.ok(b.sign(b.annC, s[0]))
	if m = b.marks(s[1]); len(m) != 1 || m[0].S("what") != "added" {
		t.Fatal(m)
	}
	// a document with marks cannot be signed; the added need is settled by a requirement that refers to it
	b.reopen(s[1])
	b.refused(b.sign(b.annC, s[1]), "1 mark to settle")
	b.add(s[1], "R", "r three", "p", n3)
	b.ok(b.sign(b.annC, s[1]))
	// now the plan hears of the new requirement
	if m = b.marks(s[2]); len(m) != 1 || m[0].S("cause") != "R3" {
		t.Fatal(m)
	}
}

func TestRemovedEntryAndNumbers(t *testing.T) {
	b := newBench(t)
	_, s := b.signedChain()
	b.reopen(s[1])
	b.ok(b.on(b.annC, s[1], func(x *act, k *Seat) error {
		e := x.Int("SELECT id FROM entries WHERE seat_id=? AND n=2", s[1])
		_, y, err := x.entry(e)
		if err != nil {
			return err
		}
		return x.remove(k, y)
	}))
	if no := b.add(s[1], "R", "again", "p", "N2"); no != "R3" {
		t.Fatal("a number was used twice", no)
	}
	b.ok(b.sign(b.annC, s[1]))
	m := b.marks(s[2])
	if len(m) != 2 || m[0].S("what") == m[1].S("what") {
		t.Fatal(m)
	}
	var gone Row
	for _, x := range m {
		if x.S("what") == "removed" {
			gone = x
		}
	}
	right := func() error { return b.on(b.annC, s[2], func(x *act, k *Seat) error { return x.right(gone, "") }) }
	b.refused(right(), "Open the document for changes first")
	b.reopen(s[2])
	b.ok(right())
	if n := b.s.a.DB.Int("SELECT COUNT(*) FROM links WHERE target='R2'"); n != 0 {
		t.Fatal("the reference to a removed entry stayed")
	}
	// imported entries get new numbers and the references inside the text follow
	b.ok(b.on(b.annC, s[2], func(x *act, k *Seat) error {
		p, err := ReadPaper("## T1 first\nFrom: R1, R77\n\n## T2 second\nWaits for:\n- T1", k.Holds)
		if err != nil {
			return err
		}
		n, lost, err := x.importPaper(k, p)
		if n != 2 || len(lost) != 1 || lost[0] != "R77" {
			t.Error(n, lost)
		}
		return err
	}))
	if l := b.row("SELECT lines FROM entries WHERE title='second'").S("lines"); l != "T3" {
		t.Fatal(l)
	}
	// a removed task that others wait for is not removed
	b.refused(b.on(b.annC, s[2], func(x *act, k *Seat) error {
		_, e, err := x.entry(x.Int("SELECT id FROM entries WHERE title='first'"))
		if err != nil {
			return err
		}
		return x.remove(k, e)
	}), "is mentioned by T4")
	b.refused(b.on(b.annC, s[2], func(x *act, k *Seat) error {
		p, err := ReadPaper("## T1 a\nWaits for:\n- T2\n\n## T2 b\nWaits for:\n- T1", k.Holds)
		if err != nil {
			return err
		}
		_, _, err = x.importPaper(k, p)
		return err
	}), "nothing could begin")
	if b.add(s[2], "T", "after", "", "R1") != "T5" {
		t.Fatal("a refused import must leave nothing behind")
	}
}

func TestChangeInTheMiddleOfAHandover(t *testing.T) {
	b := newBench(t)
	_, s := b.signedChain()
	// the page was read, then somebody changed the document, then it is signed
	b.reopen(s[1])
	old := b.seat(s[1]).I("rev")
	b.edit(s[1], "R1", "other")
	b.refused(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.sign(k, old, nil, "") }), "changed after you opened")
	// the document underneath is open: nothing above it can be signed on moving ground
	b.reopen(s[0])
	b.refused(b.sign(b.annC, s[1]), "is being changed")
	b.ok(b.on(b.annC, s[0], func(x *act, k *Seat) error { return x.discard(k) }))
	b.ok(b.sign(b.annC, s[1]))
	// discarding brings the signed text back, entry by entry
	b.reopen(s[1])
	b.edit(s[1], "R1", "wrong")
	b.add(s[1], "R", "extra", "p", "N1")
	b.ok(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.discard(k) }))
	es, err := entriesOf(b.s.a.DB, b.seat(s[1]).I("project_id"), s[1])
	if err != nil || len(es) != 2 || es[0].Title != "other" || len(es[0].Links) != 1 {
		t.Fatal(err, es)
	}
}

func TestTwoPeopleAtOnce(t *testing.T) {
	b := newBench(t)
	_, s := b.project()
	b.begin(s[0])
	b.add(s[0], "N", "one", "")
	rev := b.seat(s[0]).I("rev")
	var wg sync.WaitGroup
	good := atomic.Int64{}
	for range 12 {
		wg.Go(func() {
			if b.on(b.annC, s[0], func(x *act, k *Seat) error { return x.sign(k, rev, nil, "") }) == nil {
				good.Add(1)
			}
		})
	}
	wg.Wait()
	if good.Load() != 1 || b.s.a.DB.Int("SELECT COUNT(*) FROM versions") != 1 {
		t.Fatal(good.Load())
	}
	// the same entry is saved twice from the same state
	b.reopen(s[0])
	good.Store(0)
	for i := range 12 {
		wg.Go(func() {
			err := b.on(b.annC, s[0], func(x *act, k *Seat) error {
				return x.save(k, 1, 1, Entry{Letter: "N", N: 1, Title: fmt.Sprint(i)})
			})
			if err == nil {
				good.Add(1)
			}
		})
	}
	// and many write at once: every number is given out once
	for i := range 40 {
		wg.Go(func() {
			err := b.on(b.annC, s[0], func(x *act, k *Seat) error {
				_, err := x.add(k, Entry{Letter: "N", Title: fmt.Sprint("n", i)}, "person")
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if good.Load() != 1 || b.s.a.DB.Int("SELECT COUNT(DISTINCT n) FROM entries WHERE letter='N'") != 41 {
		t.Fatal(good.Load())
	}
}

func TestSeats(t *testing.T) {
	b := newBench(t)
	p, s := b.project()
	b.begin(s[0])
	b.add(s[0], "N", "one", "")
	// only the person in the seat writes and signs
	ben := func(id int64) error { return b.s.open(b.ben2, id, func(*act, *Seat) error { return nil }) }
	b.refused(ben(s[0]), "Only the person in this seat")
	b.ok(b.sign(b.annC, s[0]))
	// neighbouring seats can be kept apart
	b.ok(b.s.do(b.annC, p, func(x *act) error {
		x.p["apart"] = 1
		return x.Run("UPDATE projects SET apart=1 WHERE id=?", p)
	}))
	b.ok(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.place(k, b.ben, "person") }))
	b.refused(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.place(k, b.ann, "person") }), "apart")
	b.refused(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.place(k, 9999, "person") }), "cannot take a seat")
	// Ben begins, then he is removed: his seat becomes free, the document stays
	b.ok(b.on(b.ben2, s[1], func(x *act, k *Seat) error { return x.begin(k) }))
	_, err := b.s.a.DB.Run("DELETE FROM members WHERE user_id=?", b.ben)
	b.ok(err)
	b.s.tick(context.Background())
	if k := b.seat(s[1]); k.I("holder") != 0 || k.S("status") != writing {
		t.Fatal(k)
	}
	if b.s.a.DB.Int("SELECT COUNT(*) FROM notifications WHERE user_id=? AND title LIKE '%is free%'", b.ann) != 1 {
		t.Fatal("the lead was not told")
	}
	// a lead who leaves hands over to the owner
	b.ok(b.s.a.AddMember(b.ws, b.ben, "editor"))
	q, err := b.s.create(b.ws, b.ben, b.annC.WS, Beginning{Title: "Q", Idea: "I", Stations: three, First: b.ben})
	b.ok(err)
	_, err = b.s.a.DB.Run("UPDATE members SET role='viewer' WHERE user_id=?", b.ben)
	b.ok(err)
	b.s.tick(context.Background())
	if r := b.row("SELECT * FROM projects WHERE id=?", q); r.I("user_id") != b.ann {
		t.Fatal(r)
	}
	if b.s.a.DB.Int("SELECT COUNT(*) FROM seats WHERE holder=?", b.ben) != 0 {
		t.Fatal("a reader still has a seat")
	}
}

func TestQuestionReturnsTheDocument(t *testing.T) {
	b := newBench(t)
	_, s := b.signedChain()
	b.reopen(s[2])
	b.ok(b.on(b.annC, s[2], func(x *act, k *Seat) error {
		return x.question(byID(x.seats, s[1]), 0, k, "What does it mean?", true, false)
	}))
	b.refused(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.discard(k) }), "Answer it")
	b.refused(b.sign(b.annC, s[1]), "1 question waits")
	b.refused(b.sign(b.annC, s[2]), "is being changed")
	_, err := b.s.a.DB.Run("UPDATE remarks SET status='answered'")
	b.ok(err)
	b.ok(b.sign(b.annC, s[1]))
	b.ok(b.sign(b.annC, s[2]))
}

// modelSeat gives the second seat to the model and lets it begin.
func (b *bench) modelSeat(sits string) (int64, []int64) {
	b.t.Helper()
	p, s := b.project()
	b.begin(s[0])
	b.add(s[0], "N", "one", "")
	b.ok(b.sign(b.annC, s[0]))
	b.ok(b.on(b.annC, s[1], func(x *act, k *Seat) error { return x.place(k, b.ann, sits) }))
	if sits == "both" {
		b.begin(s[1])
	}
	return p, s
}

func (b *bench) ask(seat int64) error {
	return b.on(b.annC, seat, func(x *act, k *Seat) error { return x.queue(k, "") })
}

func TestModelDraftsAndNeverSigns(t *testing.T) {
	b := newBench(t)
	b.reply = func(map[string]any) (int, string) {
		return 200, `{"sign":true,"status":"signed","entries":[{"key":"a","letter":"R","title":"Drafted","lines":["p"],"from":["N1"],"signed":true}],"checklist":[],"max_requests":99}`
	}
	_, s := b.modelSeat("model")
	if !b.s.one() || b.s.one() {
		t.Fatal("exactly one request was expected")
	}
	if b.last["duty"] == nil || b.last["builds_on"].([]any)[0].(map[string]any)["entries"].([]any)[0].(map[string]any)["number"] != "N1" {
		t.Fatal(b.last)
	}
	k := b.seat(s[1])
	if k.S("status") != writing || k.I("version") != 0 || k.I("max_requests") != 20 || k.S("checks") != "Every N leads to an R" {
		t.Fatal(k)
	}
	if b.s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE seat_id=?", s[1]) != 0 {
		t.Fatal("a draft entered the document without a person")
	}
	b.refused(b.s.own(b.seat(s[1]).I("project_id"), func(x *act) error {
		return x.sign(byID(x.seats, s[1]), k.I("rev"), nil, "")
	}), "")
	d := b.row("SELECT * FROM drafts")
	b.ok(b.on(b.annC, s[1], func(x *act, k *Seat) error { _, err := x.use(k, d, []string{"0", "77"}, nil); return err }))
	b.refused(b.on(b.annC, s[1], func(x *act, k *Seat) error { _, err := x.use(k, d, []string{"0"}, nil); return err }), "put away already")
	b.ok(b.sign(b.annC, s[1]))
	if v := b.row("SELECT * FROM versions WHERE seat_id=?", s[1]); v.S("signer") != "Ann" {
		t.Fatal(v)
	}
}

func TestDraftCannotTieAKnot(t *testing.T) {
	b := newBench(t)
	_, s := b.signedChain()
	b.reopen(s[2])
	b.ok(b.on(b.annC, s[2], func(x *act, k *Seat) error { return x.place(k, b.ann, "both") }))
	b.reply = func(map[string]any) (int, string) {
		return 200, `{"entries":[{"key":"a","letter":"T","title":"A","lines":["@b"]},{"key":"b","letter":"T","title":"B","lines":["@a","T1","@nobody"]},{"letter":"T","title":"t one","lines":["T2"],"replaces":"T1"}]}`
	}
	b.ok(b.ask(s[2]))
	b.s.one()
	b.ok(b.on(b.annC, s[2], func(x *act, k *Seat) error {
		d, err := x.One("SELECT * FROM drafts")
		if err != nil {
			return err
		}
		_, err = x.use(k, d, []string{"0", "1", "2"}, nil)
		return err
	}))
	es, err := entriesOf(b.s.a.DB, b.seat(s[2]).I("project_id"), s[2])
	b.ok(err)
	if _, _, c := Plan(es); c != nil || len(es) != 4 {
		t.Fatal(c, es)
	}
}

func TestRequestsThatFail(t *testing.T) {
	b := newBench(t)
	p, s := b.modelSeat("both")
	_, err := b.s.a.DB.Run("UPDATE projects SET price=1000")
	b.ok(err)
	used := func() (int64, int64) {
		r := b.row("SELECT * FROM projects WHERE id=?", p)
		k := b.seat(s[1])
		if r.I("used_requests") != k.I("used_requests") || r.I("spent") != k.I("spent") {
			t.Fatal("seat and project count differently", r, k)
		}
		return r.I("used_requests"), r.I("spent")
	}
	b.reply = func(map[string]any) (int, string) { return 401, "" }
	b.ok(b.ask(s[1]))
	b.refused(b.ask(s[1]), "already on its way")
	b.s.one()
	if n, c := used(); n != 0 || c != 0 || b.s.a.Used(b.ws, "drafts") != 0 {
		t.Fatal("a refused request was counted", n, c)
	}
	if say := b.row("SELECT * FROM jobs ORDER BY id DESC LIMIT 1").S("say"); strings.Contains(say, "secret") || !strings.Contains(say, "401") {
		t.Fatal(say)
	}
	b.reply = func(map[string]any) (int, string) { return 200, "I would rather write a poem." }
	b.ok(b.ask(s[1]))
	b.s.one()
	if n, c := used(); n != 1 || c != 10000 || b.s.a.Used(b.ws, "drafts") != 1 {
		t.Fatal(n, c)
	}
	// the document is signed while the request is out: the paid answer is kept, not used
	b.add(s[1], "R", "by hand", "p", "N1")
	b.reply = func(map[string]any) (int, string) {
		if err := b.sign(b.annC, s[1]); err != nil {
			t.Error(err)
		}
		return 200, `{"entries":[{"letter":"R","title":"late"}]}`
	}
	b.ok(b.ask(s[1]))
	b.s.one()
	if d := b.row("SELECT * FROM drafts ORDER BY id DESC LIMIT 1"); d.S("status") != "late" {
		t.Fatal(d)
	}
	// the project is deleted while the request is out
	b.reopen(s[1])
	b.reply = func(map[string]any) (int, string) {
		if _, err := b.s.a.DB.Run("DELETE FROM projects WHERE id=?", p); err != nil {
			t.Error(err)
		}
		return 200, "{}"
	}
	b.ok(b.ask(s[1]))
	if !b.s.one() || b.s.one() {
		t.Fatal("the queue is stuck")
	}
}

func TestCeilingsHoldWithSimultaneousSeats(t *testing.T) {
	b := newBench(t)
	st := []Station{three[0]}
	for i := range 8 {
		l := string(rune('A' + i))
		st = append(st, Station{Name: l, Doc: "Doc " + l, Holds: []Shape{{l, "x", kText}}, Needs: []int{0}})
	}
	p, err := b.s.create(b.ws, b.ann, b.annC.WS, Beginning{Title: "P", Idea: "I", Stations: st, Model: true, First: b.ann})
	b.ok(err)
	ss, err := seatsOf(b.s.a.DB, p)
	b.ok(err)
	_, err = b.s.a.DB.Run("UPDATE projects SET price=1000,max_cost=100000,max_requests=100 WHERE id=?", p)
	b.ok(err)
	b.reply = func(map[string]any) (int, string) {
		time.Sleep(40 * time.Millisecond)
		return 200, `{"entries":[{"letter":"A","title":"x"}],"questions":[]}`
	}
	b.begin(ss[0].I("id"))
	b.add(ss[0].I("id"), "N", "n", "")
	b.ok(b.sign(b.annC, ss[0].I("id")))
	for _, k := range ss[1:] {
		b.ok(b.on(b.annC, k.I("id"), func(x *act, k *Seat) error { return x.place(k, 0, "model") }))
	}
	if n := b.s.a.DB.Int("SELECT COUNT(*) FROM jobs WHERE status='waiting'"); n != 8 {
		t.Fatal(n)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { b.s.one() })
	}
	most := int64(0)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for open := true; open; {
		select {
		case <-done:
			open = false
		case <-time.After(3 * time.Millisecond):
			most = max(most, b.s.a.DB.Int("SELECT spent FROM projects WHERE id=?", p))
		}
	}
	for b.s.one() {
	}
	r := b.row("SELECT * FROM projects WHERE id=?", p)
	if most > 100000 || r.I("spent") > 100000 || b.calls.Load() >= 8 || b.calls.Load() < 2 || r.I("used_requests") != b.calls.Load() {
		t.Fatal(most, r.I("spent"), b.calls.Load(), r.I("used_requests"))
	}
	if b.s.a.DB.Int("SELECT SUM(spent) FROM seats") != r.I("spent") || b.s.a.Used(b.ws, "drafts") != b.calls.Load() {
		t.Fatal("the sums differ")
	}
}

func TestStopWhileARequestIsOut(t *testing.T) {
	b := newBench(t)
	_, s := b.modelSeat("both")
	b.ok(b.ask(s[1]))
	// the process dies after the request was marked as sent
	_, err := b.s.a.DB.Run("UPDATE jobs SET status='running',cost=500")
	b.ok(err)
	b.stop()
	b.ok(b.s.a.DB.Close())
	b.open()
	if b.s.one() || b.calls.Load() != 0 {
		t.Fatal("the request was sent a second time")
	}
	if j := b.row("SELECT * FROM jobs"); j.S("status") != "unclear" || !strings.Contains(j.S("say"), "not sent again") {
		t.Fatal(j)
	}
	b.ok(b.ask(s[1])) // a person may ask again
	if !b.s.one() || b.calls.Load() != 1 {
		t.Fatal(b.calls.Load())
	}
}

func TestBigProjectAndExport(t *testing.T) {
	b := newBench(t)
	p, s := b.project()
	b.begin(s[0])
	const n = 3000
	fill := func(seat int64, letter string, from func(int) []string, ls func(int) string) {
		b.ok(b.on(b.annC, seat, func(x *act, k *Seat) error {
			for i := 1; i <= n; i++ {
				if _, err := x.add(k, Entry{Letter: letter, Title: "=cmd " + strings.Repeat("مرحبا ", 3) + fmt.Sprint(i), Lines: ls(i), Links: from(i), Effort: 100}, "person"); err != nil {
					return err
				}
			}
			return nil
		}))
		b.ok(b.sign(b.annC, seat))
	}
	none := func(int) string { return "" }
	at := time.Now()
	fill(s[0], "N", func(int) []string { return nil }, none)
	b.begin(s[1])
	fill(s[1], "R", func(i int) []string { return []string{fmt.Sprint("N", i)} }, func(int) string { return "p" })
	b.begin(s[2])
	fill(s[2], "T", func(i int) []string { return []string{fmt.Sprint("R", i)} }, func(i int) string {
		if i == 1 {
			return ""
		}
		return fmt.Sprint("T", i-1)
	})
	t.Log("written and signed in", time.Since(at))
	// every need changes at once
	b.reopen(s[0])
	_, err := b.s.a.DB.Run("UPDATE entries SET title=title||' x' WHERE seat_id=?", s[0])
	b.ok(err)
	at = time.Now()
	b.ok(b.sign(b.annC, s[0]))
	took := time.Since(at)
	t.Log("signed with", n, "marks in", took)
	if m := len(b.marks(s[1])); m != n || timed && took > 20*time.Second {
		t.Fatal(m, took)
	}
	_, err = b.s.a.DB.Run("UPDATE seats SET doc='../../etc/passwd' WHERE id=?", s[0])
	b.ok(err)
	_, err = b.s.a.DB.Run("UPDATE seats SET doc='///' WHERE id=?", s[1])
	b.ok(err)
	at = time.Now()
	raw, err := b.s.folder(b.row("SELECT * FROM projects WHERE id=?", p))
	b.ok(err)
	took = time.Since(at)
	t.Log("exported in", took)
	if timed && took > 20*time.Second {
		t.Fatal("export takes", took)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	b.ok(err)
	names := map[string]bool{}
	for _, f := range z.File {
		if names[f.Name] || strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "\\") {
			t.Error("name in the archive", f.Name)
		}
		names[f.Name] = true
		if f.Name == "tasks.csv" {
			r, _ := f.Open()
			x, _ := io.ReadAll(r)
			if !bytes.Contains(x, []byte("'=cmd")) || bytes.Contains(x, []byte(",=cmd")) {
				t.Error("a formula in the table")
			}
		}
	}
	if !names["01-etc-passwd.md"] || !names["02-document.md"] || !names["folder.html"] || !names["drawings/3-plan.svg"] {
		t.Error(names)
	}
	_, _, cols, rows, gaps, err := b.s.matrixOf(b.row("SELECT * FROM projects WHERE id=?", p), "N")
	if err != nil || len(rows) != n || len(cols) != 2 || gaps != 0 || rows[n-1].Cells[1].Nos[0].No != fmt.Sprint("T", n) {
		t.Fatal(err, len(rows), gaps)
	}
}

// The demo is told backwards from the moment it is made. It has to work on every weekday, at every hour and in every month.
func TestDemoOnAnyDay(t *testing.T) {
	b, seen := newBench(t), ""
	var ws, owner int64
	b.ok(b.s.a.SeedDemo(func(a *platform.App, w, o int64) error { ws, owner = w, o; return nil }))
	for i := range int64(13) {
		now := int64(1769900000) + i*(29*86400+7*3600+13)
		db := b.s.a.DB
		for _, table := range []string{"projects", "procedures", "terms", "days_off"} {
			_, err := db.Run("DELETE FROM "+table+" WHERE workspace_id=?", ws)
			b.ok(err)
		}
		b.ok(seedAt(b.s.a, ws, owner, now))
		if late := db.Int("SELECT COUNT(*) FROM events WHERE created_at>?", now) + db.Int("SELECT COUNT(*) FROM versions WHERE created_at>?", now) + db.Int("SELECT COUNT(*) FROM hours WHERE day>?", dayOf(now)); late > 0 {
			t.Error("something happens in the future", now, late)
		}
		is := fmt.Sprint(db.Int("SELECT COUNT(*) FROM events"), db.Int("SELECT COUNT(*) FROM doubts WHERE status='open'"), db.Int("SELECT COUNT(*) FROM entries"), db.Int("SELECT COUNT(*) FROM projects WHERE workspace_id=? AND status='finished'", ws), db.Int("SELECT SUM(minutes) FROM hours"))
		if seen == "" {
			seen = is
		} else if is != seen {
			t.Error("the demo differs from day to day:", now, seen, is)
		}
	}
}

func TestDemoIsConsistent(t *testing.T) {
	b := newBench(t)
	b.ok(b.s.a.SeedDemo(func(a *platform.App, ws, owner int64) error { return Seed(a, ws, owner) }))
	db := b.s.a.DB
	if n := db.Int("SELECT COUNT(*) FROM projects WHERE workspace_id<>?", b.ws); n != 3 {
		t.Fatal(n)
	}
	if db.Int("SELECT COUNT(*) FROM doubts WHERE status='open'") < 3 || db.Int("SELECT COUNT(*) FROM events WHERE created_at>?", platform.Now()) > 0 || db.Int("SELECT COUNT(*) FROM jobs WHERE status IN ('waiting','running')") > 0 {
		t.Fatal("the demo does not show what it should")
	}
	vs, err := db.All("SELECT * FROM versions")
	b.ok(err)
	for _, v := range vs {
		i, es := unpack(v.S("body"))
		if _, h := hashOf(i, es); h != v.S("hash") {
			t.Error("checksum of version", v.I("id"))
		}
	}
}
