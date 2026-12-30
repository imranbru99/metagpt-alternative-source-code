package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/metagpt-alternative-source-code/internal/platform"
)

// play performs the demo as a small play: every line goes through the same functions as real work, on a clock that
// starts some weeks ago. So versions, marks and history are the real thing.
type play struct {
	s     *service
	ws    int64
	clock int64
	now   int64 // the moment the demo is made
	p     int64
	who   map[string]int64
	err   error
}

func (p *play) at(daysAgo, hour int64) {
	p.clock = (p.now/86400-daysAgo)*86400 + hour*3600
	if n := p.now - 60; p.clock > n {
		p.clock = n
	}
}

// on lets a person act in the seat of a document.
func (p *play) on(who, doc string, fn func(*act, *Seat) error) {
	if p.err != nil {
		return
	}
	p.err = p.s.change(p.who[who], func(db store) (Row, error) { return db.One("SELECT * FROM projects WHERE id=?", p.p) }, func(x *act) error {
		for _, k := range x.seats {
			if k.S("doc") == doc || doc == "" {
				return fn(x, k)
			}
		}
		return platform.ErrNotFound
	})
	if p.err != nil {
		p.err = fmt.Errorf("demo, %s in %s: %w", who, doc, p.err)
	}
	p.clock += 240
}

func (p *play) begin(who string, b Beginning) {
	if p.err != nil {
		return
	}
	for _, r := range Ready() {
		if r.Name == b.Procedure {
			b.Stations = r.Stations
		}
	}
	w, err := p.s.a.DB.One("SELECT * FROM workspaces WHERE id=?", p.ws)
	if err == nil {
		b.Model = true
		p.p, err = p.s.create(p.ws, p.who[who], w, b)
	}
	p.err = err
}

func (p *play) seat(who, doc, holder, sits string) {
	p.on(who, doc, func(x *act, k *Seat) error { return x.place(k, p.who[holder], sits) })
}

func (p *play) take(who, doc, intro string) {
	p.on(who, doc, func(x *act, k *Seat) error {
		if err := x.begin(k); err != nil {
			return err
		}
		return x.set(k, true, Row{"intro": intro})
	})
}

// write adds an entry. What it says after the letter is: title, text, lines, numbers it comes from.
func (p *play) write(who, doc, letter, title, text, ls, from string, effort int64) {
	p.on(who, doc, func(x *act, k *Seat) error {
		get := map[string]string{"title": title, "body": text, "lines": ls, "links": from, "effort": hundredths(effort)}
		e, err := x.form(k, letter, func(f string) string { return get[f] })
		if err != nil {
			return err
		}
		if err := x.circleAfter(k, e); err != nil {
			return err
		}
		if _, err = x.add(k, e, "person"); err != nil {
			return err
		}
		return x.set(k, true, Row{})
	})
}

func (p *play) sign(who, doc, note string) {
	p.on(who, doc, func(x *act, k *Seat) error {
		return x.sign(k, k.I("rev"), k.Checks, note)
	})
}

func (p *play) entry(who, doc, no string, fn func(*act, *Seat, Entry) error) {
	p.on(who, doc, func(x *act, k *Seat) error {
		es, err := entriesOf(x, x.pid(), k.I("id"))
		if err != nil {
			return err
		}
		i := slices.IndexFunc(es, func(e Entry) bool { return e.No() == no })
		if i < 0 {
			return userErr("there is no " + no)
		}
		return fn(x, k, es[i])
	})
}

func (p *play) result(who, doc, state, note string, nos ...string) {
	for _, no := range nos {
		p.entry(who, doc, no, func(x *act, k *Seat, e Entry) error { return x.result(k, e, state, note) })
	}
}

func (p *play) hours(who, doc string, hundredthsOfHours int64, note string) {
	p.on(who, doc, func(x *act, k *Seat) error {
		_, err := x.Insert("hours", Row{"project_id": x.pid(), "seat_id": k.I("id"), "user_id": x.uid, "minutes": hundredthsOfHours * 60 / 100, "day": dayOf(x.s.now()), "note": note, "created_at": x.s.now()})
		return err
	})
}

func (p *play) limits(who, doc string, hours, rate, requests, cost int64) {
	p.on(who, doc, func(x *act, k *Seat) error {
		return x.set(k, false, Row{"max_minutes": hours * 60, "rate": rate, "max_requests": requests, "max_cost": cost * 10000})
	})
}

// Seed fills the demo workspace.
func Seed(a *platform.App, ws, owner int64) error { return seedAt(a, ws, owner, platform.Now()) }

func seedAt(a *platform.App, ws, owner, now int64) error {
	p := &play{ws: ws, now: now, who: map[string]int64{}}
	p.s = newService(context.Background(), a)
	p.s.now = func() int64 { return p.clock }
	for _, n := range []string{"owner", "manager", "editor"} {
		p.who[n] = a.DB.Int("SELECT id FROM users WHERE email=?", n+"@demo.test")
	}
	p.at(60, 9)
	if err := p.s.starter(ws, owner); err != nil {
		return err
	}
	for _, t := range [][2]string{{"Berth", "A numbered place at the quay for one boat, with a length and a depth."}, {"Tide window", "The hours in which the water at a berth is deep enough for a boat to come or go."}, {"Skipper", "Whoever brings a boat in. Often not its owner."}} {
		if _, err := a.DB.Insert("terms", Row{"workspace_id": ws, "created_by": owner, "word": t[0], "meaning": t[1], "created_at": p.clock, "updated_at": p.clock}); err != nil {
			return err
		}
	}
	off := time.Unix(now, 0).UTC().AddDate(0, 0, 9)
	for off.Weekday() == time.Saturday || off.Weekday() == time.Sunday {
		off = off.AddDate(0, 0, 1)
	}
	if _, err := a.DB.Insert("days_off", Row{"workspace_id": ws, "created_by": owner, "name": "Harbour festival", "first_day": off.Format(dayForm), "last_day": off.Format(dayForm), "created_at": p.clock, "updated_at": p.clock}); err != nil {
		return err
	}
	p.openDay()
	p.quay()
	p.tender()
	if p.err != nil {
		return p.err
	}
	_, err := a.DB.Run("DELETE FROM notifications WHERE user_id IN (SELECT user_id FROM members WHERE workspace_id=?) AND id NOT IN (SELECT id FROM notifications ORDER BY id DESC LIMIT 6)", ws)
	return err
}

func (p *play) openDay() {
	p.at(58, 9)
	p.begin("owner", Beginning{Title: "Harbour open day", Idea: "One Sunday on which the town may look behind the gates of Larkmoor harbour.", Procedure: "Public event", First: p.who["owner"]})
	for d, w := range map[string]string{"Programme": "editor", "Safety plan": "manager", "Schedule": "editor", "Look back": "owner"} {
		p.seat("owner", d, w, "person")
	}
	p.take("owner", "Occasion", "")
	p.write("owner", "Occasion", "N", "The town knows what the harbour does", "Most people have never been past the gate. They should see the work, not a brochure.", "", "", 0)
	p.write("owner", "Occasion", "N", "Young people hear about the jobs", "Two apprenticeships are open every year and nobody applies.", "", "", 0)
	p.write("owner", "Occasion", "G", "At most 900 euros", "Without the wages of our own people.", "", "", 0)
	p.sign("owner", "Occasion", "")
	p.at(55, 10)
	p.take("editor", "Programme", "")
	p.write("editor", "Programme", "P", "The crane lifts a boat", "Every full hour, with somebody who explains it.", "Visitors stand behind the yellow line\nOne lift takes less than ten minutes", "N1", 0)
	p.write("editor", "Programme", "P", "A table with two apprentices", "They show their logbooks and answer questions.", "Both have agreed\nThe application form lies on the table", "N2", 0)
	p.sign("editor", "Programme", "")
	p.at(52, 11)
	p.take("manager", "Safety plan", "")
	p.write("manager", "Safety plan", "S", "A barrier around the crane", "Eight metres in every direction.", "Two people stand at the barrier during a lift\nNo lift above wind force 5", "P1", 0)
	p.write("manager", "Safety plan", "S", "A way for the ambulance", "The table stands left of the gate, so that the road stays free.", "Three metres are free at the gate", "P2", 0)
	p.sign("manager", "Safety plan", "The fire service came on Tuesday.")
	p.at(49, 9)
	p.take("editor", "Schedule", "")
	p.write("editor", "Schedule", "T", "Borrow barriers from the town", "", "", "S1", 50)
	p.write("editor", "Schedule", "T", "Rehearse one lift", "", "T1", "P1, S1", 100)
	p.write("editor", "Schedule", "T", "Print the application form", "", "", "P2", 25)
	p.write("editor", "Schedule", "T", "Mark the free road", "", "T1", "S2", 25)
	p.sign("editor", "Schedule", "")
	p.at(37, 16)
	p.result("editor", "Schedule", "done", "", "T1", "T2", "T3", "T4")
	p.at(35, 10)
	p.take("owner", "Look back", "")
	p.write("owner", "Look back", "L", "The crane was the reason to come", "About 240 visitors, most of them at eleven. Next time a lift every half hour in the morning.", "", "P1", 0)
	p.write("owner", "Look back", "L", "The table needs a sign", "People took the apprentices for visitors. Three forms were filled in all the same.", "", "P2", 0)
	p.sign("owner", "Look back", "")
	p.on("owner", "", func(x *act, _ *Seat) error {
		x.p["status"] = "finished"
		v := "240 visitors, three applications, 610 euros. We do it again."
		if err := x.Run("UPDATE projects SET status='finished',verdict=?,closed_at=? WHERE id=?", v, x.s.now(), x.pid()); err != nil {
			return err
		}
		return x.log(0, "finished the project", v)
	})
}

func (p *play) quay() {
	const need, req, des, plan, test = "Need", "Requirements", "Design", "Work plan", "Test plan"
	p.at(26, 9)
	start := time.Unix(p.clock, 0).UTC().AddDate(0, 0, 14)
	for start.Weekday() != time.Monday {
		start = start.AddDate(0, 0, 1)
	}
	p.begin("owner", Beginning{Title: "Quay bookings", Idea: "Visiting boats should be able to reserve a berth at Larkmoor harbour online, instead of calling an office that is closed when they arrive.", Procedure: "Software feature", Start: start.Format(dayForm), First: p.who["owner"]})
	p.seat("owner", req, "manager", "person")
	p.seat("owner", des, "editor", "both")
	p.seat("owner", plan, "manager", "person")
	p.seat("owner", test, "editor", "person")
	p.seat("owner", "Release notes", "owner", "person")
	p.limits("owner", need, 6, 6000, 0, 0)
	p.limits("owner", req, 16, 5500, 10, 100)
	p.limits("owner", des, 24, 6200, 20, 300)
	p.limits("owner", plan, 8, 5500, 10, 100)
	p.limits("owner", test, 12, 6200, 10, 100)
	p.on("owner", "", func(x *act, _ *Seat) error {
		return x.Run("UPDATE projects SET price=300,max_cost=10000000 WHERE id=?", x.pid())
	})
	p.take("owner", need, "Written after talking to the two clerks and eleven skippers in the last week of the season.")
	p.write("owner", need, "N", "A skipper knows before arriving whether there is a berth", "Boats arrive after six, the office closes at five. Last summer about forty boats turned around in front of the harbour.", "", "", 0)
	p.write("owner", need, "N", "The clerks see on one page who comes today", "Today there is a paper list, and a second one next to the radio. They do not always agree.", "", "", 0)
	p.write("owner", need, "N", "Nobody gets a berth that is too shallow", "Berths 9 to 14 fall dry at spring tide. A deep boat was damaged there in May.", "", "", 0)
	p.write("owner", need, "G", "No payments online", "The harbour has a till and wants to keep it.", "", "", 0)
	p.write("owner", need, "G", "It runs on the machine in the office", "There is no budget for a monthly fee.", "", "", 0)
	p.hours("owner", need, 450, "Talks with skippers and clerks")
	p.sign("owner", need, "Read by both clerks.")

	p.at(23, 10)
	p.take("manager", req, "Left out on purpose: payments, a list of regular guests, and photos of the boats.")
	for _, r := range [][4]string{
		{"Find a free berth", "The skipper enters arrival, departure, length and draught of the boat.", "Only berths that are free and long enough are shown\nThe answer comes in under two seconds", "N1"},
		{"Reserve without an account", "Name, boat and phone number are enough.", "The confirmation has a number the clerk can find\nA reservation takes under two minutes", "N1"},
		{"Respect the tide", "A berth is only offered if the water is deep enough during the whole stay.", "A boat with 2.10 m draught is not offered berth 9 at spring tide\nThe tide table of the port authority is used", "N3"},
		{"Today's list", "One page with everybody who arrives, stays or leaves today.", "It fits on one printed page\nIt shows a change within a minute", "N2"},
		{"Cancel by the number", "Whoever has the number of the confirmation can cancel until noon of the day of arrival.", "The berth is free again at once\nThe clerks see who cancelled", "N1, N2"},
		{"Hold a berth for the lifeboat", "Berth 1 is never offered.", "Berth 1 does not appear in any search", "N3"},
	} {
		p.write("manager", req, "R", r[0], r[1], r[2], r[3], 0)
	}
	p.hours("manager", req, 975, "")
	p.sign("manager", req, "")

	p.at(19, 9)
	p.take("editor", des, "One program on the machine in the office. No outside service is needed to reserve a berth.")
	p.write("editor", des, "C", "Booking pages", "What skippers see. Works on a phone in the sun.", "C2: asks for free berths\nC2: sends the reservation", "R1, R2, R5", 0)
	p.write("editor", des, "C", "Berth keeper", "The only part that decides who gets a berth. Two requests for the same berth are answered one after the other.", "C3: asks for the depth\nC4: reports every change", "R1, R2, R5, R6", 0)
	p.write("editor", des, "C", "Tide table", "Reads the yearly file of the port authority and answers with the lowest water of a stay.", "", "R3", 0)
	p.write("editor", des, "C", "Office page", "Today's list for screen and paper.", "C2: marks a boat as arrived", "R4, R5", 0)
	p.write("editor", des, "D", "Berth", "", "number: whole number\nlength: metres\ndepth: metres at chart zero\nheld: never offered", "R1, R6", 0)
	p.write("editor", des, "D", "Reservation", "", "D1: takes\nnumber: six characters\nboat: text\nlength and draught: metres\narrives, leaves: day\nphone: text\ncancelled at: time", "R2, R5", 0)
	p.write("editor", des, "D", "Low water", "", "time: minute\nheight: metres", "R3", 0)
	p.write("editor", des, "F", "A skipper reserves a berth", "", "C1 > C2: asks for free berths\nC2 > C3: asks for the lowest water\nC3 > C2: 1.4 m on Tuesday 04:10\nC2 > C1: four berths\nC1 > C2: reserves berth 6\nC2 > C4: a new arrival", "R1, R2, R3", 0)
	p.hours("editor", des, 1400, "")
	p.sign("editor", des, "")

	p.at(15, 9)
	p.take("manager", plan, "")
	for _, t := range []struct {
		title, after, from string
		d                  int64
	}{{"Read the tide file", "", "C3, D3", 150}, {"Store berths and reservations", "", "C2, D1, D2", 200}, {"Search for free berths", "T1, T2", "C2", 250}, {"Pages for skippers", "T3", "C1, F1", 300}, {"Cancel by number", "T2", "C1, C2", 100}, {"Today's list", "T2", "C4", 150}, {"A week next to the paper list", "T4, T5, T6", "C1, C2, C3, C4", 500}} {
		p.write("manager", plan, "T", t.title, "", t.after, t.from, t.d)
	}
	p.hours("manager", plan, 325, "")
	p.sign("manager", plan, "Efforts agreed with Elena.")
	p.at(8, 15)
	p.result("editor", plan, "done", "", "T1", "T2")

	// the clerks notice something, and the requirement changes
	p.at(6, 9)
	p.on("manager", req, func(x *act, k *Seat) error {
		return x.reopen(k, "The clerks want to be able to help boats that arrive late, and noon is too early for cancelling.")
	})
	p.entry("manager", req, "R5", func(x *act, k *Seat, e Entry) error {
		e.Body = "Whoever has the number of the confirmation can cancel until six in the evening of the day of arrival. After that only the office can do it."
		return x.save(k, e.ID, e.Row.I("rev"), e)
	})
	p.entry("manager", req, "R3", func(x *act, k *Seat, e Entry) error {
		e.Body = "A berth is only offered if the water is deep enough during the whole stay, with 30 cm to spare."
		return x.save(k, e.ID, e.Row.I("rev"), e)
	})
	p.write("manager", req, "R", "A berth for late arrivals", "The office can keep up to two berths free until eight in the evening.", "Kept berths are marked in today's list\nAt eight they are offered to everybody", "N1, N2", 0)
	p.hours("manager", req, 150, "Second round with the clerks")
	p.sign("manager", req, "After the talk with the clerks on Monday.")
	p.at(5, 9)
	p.on("editor", des, func(x *act, k *Seat) error { return x.reopen(k, "Later cancelling and kept berths.") })
	p.entry("editor", des, "D3", func(x *act, k *Seat, e Entry) error {
		d, err := x.One("SELECT * FROM doubts WHERE entry_id=? AND status='open'", e.ID)
		if err != nil {
			return err
		}
		return x.right(d, "The 30 cm are added in C3, the stored heights stay as they are.")
	})
	p.hours("editor", des, 200, "")
	p.draft()

	p.at(4, 10)
	p.take("editor", test, "Every case can be repeated with the sample harbour of twelve berths.")
	p.write("editor", test, "Q", "Search with a long boat", "Twelve berths, boat of 14 m.", "Only berths 2, 3 and 7 are shown", "R1", 0)
	p.write("editor", test, "Q", "Reserve with a stopwatch", "Three people who have never seen it.", "Everybody has a confirmation in under two minutes", "R2", 0)
	p.write("editor", test, "Q", "Deep boat at spring tide", "Draught 2.10 m, 14 March.", "Berth 9 is not shown\nBerth 6 is shown", "R3", 0)
	p.write("editor", test, "Q", "Berth 1 stays hidden", "", "No search shows berth 1, not even an empty harbour", "R6", 0)
	p.write("editor", test, "Q", "Print a full day", "Thirty boats.", "One page, readable from a metre away", "R4", 0)
	p.hours("editor", test, 275, "")
	p.at(1, 14)
	p.on("editor", test, func(x *act, k *Seat) error {
		for _, r := range x.seats {
			if r.S("doc") != req {
				continue
			}
			e := x.Int("SELECT id FROM entries WHERE project_id=? AND letter='R' AND n=7", x.pid())
			return x.question(r, e, k, "Who decides which two berths are kept, and can a kept berth be a deep one? I cannot write the case without knowing it.", true, false)
		}
		return platform.ErrNotFound
	})
	p.on("owner", des, func(x *act, k *Seat) error {
		e := x.Int("SELECT id FROM entries WHERE project_id=? AND letter='C' AND n=4", x.pid())
		_, err := x.Insert("remarks", Row{"project_id": x.pid(), "seat_id": k.I("id"), "entry_id": e, "user_id": x.uid, "kind": "comment", "body": "The printer in the office only does black and white. Please no colours that carry a meaning.", "version": k.I("version"), "created_at": x.s.now()})
		return err
	})
}

// draft puts a hand-written sample in the place where the answer of a model would be.
func (p *play) draft() {
	p.on("editor", "Design", func(x *act, k *Seat) error {
		j, err := x.Insert("jobs", Row{"workspace_id": p.ws, "project_id": x.pid(), "seat_id": k.I("id"), "user_id": x.uid, "wish": "Only what the new requirement changes.", "status": "done", "cost": 12300, "tokens": 4100, "say": "Sample of the demo, written by hand.", "created_at": x.s.now(), "started_at": x.s.now(), "ended_at": x.s.now() + 21})
		if err != nil {
			return err
		}
		for _, t := range [][2]any{{"seats", k.I("id")}, {"projects", x.pid()}} {
			if err := x.Run("UPDATE "+t[0].(string)+" SET used_requests=used_requests+1,spent=spent+12300 WHERE id=?", t[1]); err != nil {
				return err
			}
		}
		d := Draft{Entries: []Proposal{
			{Key: "a", Letter: "C", Title: "Tide table", Body: "Reads the yearly file of the port authority and answers with the lowest water of a stay, less 30 cm.", Links: []string{"R3"}, Replaces: "C3"},
			{Key: "b", Letter: "C", Title: "Kept berths", Body: "Knows which berths the office keeps for late arrivals, and lets them go at eight in the evening.", Lines: "C2: tells which berths are kept", Links: []string{"R7"}},
			{Key: "c", Letter: "F", Title: "The office lets a kept berth go", Lines: "@b > C2: berth 5 is free\nC2 > C4: a change for today's list", Links: []string{"R7"}},
		}, Questions: []Wondering{{"R7", "Should a berth that nobody took by eight still appear as kept in the list of the day?"}}, Left: []string{"“Payment terminal” has the letter “P”, which this document does not hold."}}
		b, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err := x.Insert("drafts", Row{"project_id": x.pid(), "seat_id": k.I("id"), "job_id": j, "body": string(b), "note": "Sample of the demo, written by hand.", "created_at": x.s.now()}); err != nil {
			return err
		}
		return x.log(k.I("id"), "received a draft by the model", "3 entries, 1 question")
	})
	if form := "2006-01"; p.err == nil && time.Unix(p.clock, 0).UTC().Format(form) == time.Unix(p.now, 0).UTC().Format(form) {
		p.s.a.Meter(p.ws, "drafts", 1)
	}
}

func (p *play) tender() {
	p.at(2, 11)
	p.begin("manager", Beginning{Title: "Tender for the harbour lights", Idea: "The town asks for offers to replace 34 lamps along the quay. The offer has to be there in four weeks.", Procedure: "Answer to a tender", Apart: true, First: p.who["manager"]})
	p.seat("manager", "Answers", "editor", "person")
	p.take("manager", "Demands", "Call of the town, 18 pages. Page numbers in brackets.")
	p.write("manager", "Demands", "M", "34 lamps, warm white", strings.Join([]string{"2,700 K or lower, because of the bats [p. 4].", "Offers with other colours are not read."}, " "), "", "", 0)
	p.write("manager", "Demands", "M", "Salt water for ten years", "A written promise of the maker is asked for [p. 6].", "", "", 0)
	p.write("manager", "Demands", "W", "Dimmed after midnight", "Counts for ten points of a hundred [p. 11].", "", "", 0)
}
