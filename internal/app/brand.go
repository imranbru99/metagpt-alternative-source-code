package app

import "github.com/imranbru99/metagpt-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Chainstitch", Tagline: "Every document holds the next one",
	Description: "Chainstitch is a self-hosted workspace for projects that run on documents: need, requirements, design, plan, tests, release. Each seat signs what it hands over. When something changes, every place that depends on it is marked.",
	Repo:        "https://github.com/imranbru99/metagpt-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "users", Title: "Seats with a written duty", Text: "A seat has a duty, the documents it needs, the one it delivers and a checklist. A person sits there, a model, or a model that drafts and a person who signs."},
		{Icon: "check", Title: "Hand-overs that can be refused", Text: "The checklist runs against the document. If something is missing, the hand-over is refused with the exact numbers: “No C refers to R4”."},
		{Icon: "share", Title: "Links from need to release", Text: "Requirements, components, tasks and test cases have numbers that are never used twice. Follow one line from the first need to the release note."},
		{Icon: "bell", Title: "A change finds its way", Text: "Sign a new version, and every place that rests on a changed entry is marked with the old and the new words, until somebody confirms or corrects it."},
		{Icon: "chart", Title: "A matrix of what is missing", Text: "One table shows which requirement has no component, no task or no test. The gaps are coloured, and you can show only those."},
		{Icon: "layers", Title: "Drawings out of the text", Text: "Components, flows, data model and the plan with its critical path are drawn by the program from the entries. They are never out of step with the text."},
		{Icon: "mail", Title: "Questions tied to a place", Text: "Send a document back with a question about R3. The answer stays with R3, and the document cannot be signed while the question is open."},
		{Icon: "shield", Title: "Signatures of people", Text: "Every version keeps its signer, what they confirmed, what it rests on and a checksum. A model has no way to sign, and no text can change that."},
		{Icon: "clock", Title: "Time, cost and ceilings", Text: "Hours of people and requests of the model are counted for each seat. A request that could go over a ceiling is not sent."},
		{Icon: "gear", Title: "Your own procedures", Text: "Four procedures come with it: software, event, tender and product. Build your own from seats, letters and checklists. Circles are found before you begin."},
		{Icon: "folder", Title: "The folder is yours", Text: "Take the whole project with you as Markdown, HTML or ZIP with drawings and signatures, and the tasks as CSV."},
		{Icon: "code", Title: "Open to your build server", Text: "Read documents, add entries and report test results through the API. Only the signature stays with people."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need a language model?", A: "No. Checklists, links, marks, matrix, drawings, versions and exports are plain rules on your own server. Without a model, people sit in all seats, and the page says that drafts are not available. Any service with an OpenAI-compatible address, or a local one, can be connected."},
		{Q: "What can the model do?", A: "Draft entries for the document of its seat, and suggest questions about earlier documents. A person picks what is taken over and signs. The model has no tools, cannot run code, and does not see other projects."},
		{Q: "Does it write and run the software?", A: "No. It carries the documents around the software: what is needed, how it is built, who does what, how it is tested. The code stays in your repository, and your build server can report test results through the API."},
		{Q: "What is marked when a document changes?", A: "Every entry that refers directly to a changed or removed one, with the difference. Places further down the chain are listed as “may follow”. They are only marked once the document between them really changes, so a small correction does not alarm the whole project."},
		{Q: "Is the checklist proof that a document is good?", A: "It proves that nothing is left out: every requirement has a component, every task an effort. Whether the content is right is decided by the person who signs. Lines the program cannot check are confirmed by that person, by name."},
		{Q: "Can one person take several seats?", A: "Yes, unless the project keeps neighbouring seats apart. Then the person who writes the requirements cannot also sign the design that rests on them."},
		{Q: "What happens when somebody leaves?", A: "Their seats become free within a minute, the lead gets a message, and the documents stay as they are. If the lead leaves, the owner of the workspace takes over."},
		{Q: "Who sees a project?", A: "Everybody in the workspace. Projects cannot be hidden from members. If two teams must not read each other's documents, give them two workspaces."},
		{Q: "Is it connected to MetaGPT?", A: "No. Chainstitch is independent software. It shares one idea with MetaGPT, a team of roles that hand each other documents, and is not made or endorsed by its authors."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Swatch", Blurb: "For one or two real projects.", Limits: map[string]int64{"projects": 3, "drafts": 40, "seats": 3}, Perks: []string{"3 open projects", "40 drafts by the model a month", "Unlimited documents and versions", "3 members"}},
		{Key: "team", Name: "Bolt", Blurb: "For a team with several projects.", Price: 2400, Limits: map[string]int64{"projects": 40, "drafts": 1500, "seats": 20}, Perks: []string{"40 open projects", "1,500 drafts by the model a month", "Unlimited documents and versions", "20 members"}},
		{Key: "large", Name: "Mill", Blurb: "For organisations.", Price: 8900, Limits: map[string]int64{"projects": -1, "drafts": -1, "seats": -1}, Perks: []string{"Unlimited projects", "Unlimited drafts by the model", "Unlimited documents and versions", "Unlimited members"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/projects", Label: "Projects", Icon: "folder", Min: "viewer"}, {Href: "/app/procedures", Label: "Procedures", Icon: "share", Min: "viewer"}, {Href: "/app/terms", Label: "Glossary", Icon: "book", Min: "viewer"}, {Href: "/app/days_off", Label: "Days off", Icon: "clock", Min: "viewer"},
	},
	Metrics: map[string]string{"drafts": "drafts by the model"},
	About: []string{
		"In a chain stitch, every loop holds the one before it. Pull on one and you see at once which others move. Projects work the same way, only that the thread is usually invisible: somebody changes a requirement, and three weeks later a test fails that nobody connected with it.",
		"Chainstitch makes the thread visible. Each document is written by one seat, checked against its list and signed by a person. What rests on it knows that it does.",
	},
	DocsIntro: "Read projects and documents, add entries and report results from your own programs. Documents are signed by people in the browser, never through the API.",
	Post: platform.Post{
		Title:   "How to tell a requirement from a wish",
		Summary: "Four questions that take ten minutes and save a week, with an example from a small harbour.",
		Body: `Most requirements fail long before anybody builds something. They fail in the sentence. "The booking should be easy" sounds like a requirement, but no two people would agree on the day it is met.

The first question is: how would a stranger tell? Give the sentence to somebody who was not in the meeting and ask how they would check it. If they have to ask you what you meant, write down the answer instead of the sentence. "A skipper without an account can book a berth in under two minutes" is something a stranger can check with a watch.

The second question is: which need does it come from? A harbour we use as an example once asked for a photo of every boat. Nobody could say why. After some searching it turned out that a clerk had wanted to recognise boats at night. The need was a light at the pier. A requirement that comes from no need is usually somebody's favourite solution.

The third question is: what happens when it is not met? If the honest answer is "nothing much", it is a wish. Wishes are welcome, but they should stand on their own list, because they are the first to go when time runs out, and everybody should know that before.

The fourth question is: what did we leave out on purpose? Write one paragraph about it. It is the most useful paragraph of the whole document. Half a year later nobody remembers that payments were left out because the harbour has a till, and somebody will build them.

When the four answers are there, give every requirement a number and never use a number twice. From then on a design can say that a part exists because of requirement 4, a test can say which requirement it proves, and when number 4 changes you know whom to ask. That is all the method there is. The rest is the discipline to sign only what you have read.`,
	},
}
