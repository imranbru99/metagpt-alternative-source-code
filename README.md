<p align="center"><img src="web/static/icon.svg" width="72" alt="Chainstitch logo"></p>
<h1 align="center">Chainstitch: MetaGPT alternative in Go</h1>
<p align="center">A self-hosted workspace that carries a project from one idea to the release as a chain of signed documents.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![A project as a chain of seven documents, with one sent back and eight places that may be out of date](docs/screenshots/project.jpg)

## What it does

MetaGPT became known for one idea: a single line goes through a product manager, an architect, a project manager, an engineer and a tester, and each of them hands a written document to the next. Chainstitch gives that chain to real teams. People sit in the seats, a language model can draft for them, and only people sign.

- **Seats**: each has a written duty, the documents it needs, the document it delivers and a checklist. A person sits there, a model, or a person who gets drafts from a model
- **Hand-overs that can be refused**: the checklist runs against the document and names what is missing, for example “No C refers to R7”. Points that only a person can judge are confirmed one by one and kept with the signature
- **Everything has a number**: needs, requirements, components, tasks and test cases refer to each other. Numbers are never used twice, also not after deletion or import
- **A change finds its way**: sign a new version, and every place that rests on a changed entry is marked with the old and the new words, until somebody says “still right” or corrects it. Before you sign, you see what will be marked
- **Questions tied to a place**: send a document back with a question about R3. It cannot be signed again while the question is open
- **Matrix**: which requirement has no component, no task or no test
- **Drawings out of the text**: parts, flows, data model, and the work plan with its critical path and days off. The program draws them as SVG from the entries
- **Versions**: signer, confirmed points, what it rested on, a checksum, and a word-by-word comparison
- **Time, cost and ceilings**: hours of people and requests of the model for each seat. A request that could go over a ceiling is not sent, also when several seats ask at the same moment
- **Your own procedures**: software feature, public event, answer to a tender and new product come with it. Build others from seats, letters and rules. Circles are refused
- **Take it with you**: the whole folder as Markdown, HTML or ZIP with drawings and signatures, tasks and matrix as CSV. Markdown can be imported again
- **For build servers**: report through the API which test cases passed. Signing is not possible there

## Screenshots

| A change and its marks | Matrix with gaps |
| --- | --- |
| ![A design with marked entries and the checklist for the hand-over](docs/screenshots/change.jpg) | ![Requirements against components, tasks and test cases](docs/screenshots/matrix.jpg) |

| Drawings out of the text | A draft to pick from |
| --- | --- |
| ![Parts of a design and a flow](docs/screenshots/drawings.jpg) | ![A draft with a changed entry, two new ones and a question](docs/screenshots/draft.jpg) |

| What changed between two versions | Time and cost |
| --- | --- |
| ![Comparison of two versions](docs/screenshots/compare.jpg) | ![Hours, cost and ceilings of each seat](docs/screenshots/costs.jpg) |

| My desk | A procedure |
| --- | --- |
| ![Seats that wait for a person](docs/screenshots/desk.jpg) | ![Seats with duties and rules](docs/screenshots/procedure.jpg) |

| Public site | Administration |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | ![Administration](docs/screenshots/admin.jpg) |

<p align="center"><img src="docs/screenshots/mobile.jpg" width="260" alt="A test plan on a phone"></p>

Larkmoor harbour and all other demo content are invented. The draft in the demo was written by hand and says so, so that you can see that part without a connection.

## API example

Create a key under **API keys**. In the demo, “Quay bookings” is project 2:

```bash
curl "http://127.0.0.1:8080/api/v1/projects/2" \
  -H "Authorization: Bearer $API_KEY"
```

```bash
curl -X POST "http://127.0.0.1:8080/api/v1/projects/2/results" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"number": "Q1", "state": "passed", "note": "build 118"}'
```

Projects, documents, signed versions, entries and results are described under **Docs** in the running app.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, all modules |
| Editor | Create and change records, start work |
| Viewer | Read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/metagpt-alternative-source-code.git
cd metagpt-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Chainstitch works without one. Numbers, checklists, marks, matrix, drawings, plan, versions and exports are plain rules on your server. Without a model there are no drafts, and the app says so where they would appear.

With any OpenAI-compatible endpoint, the lead of a project decides seat by seat whether the model may draft.

- A model never signs. Where the model alone sits in a seat, the lead of the project signs
- A draft changes nothing by itself. A person picks entries from it, and entries that came from a draft are labelled
- The model has no tools. Ideas, documents and imported texts are given to it as material, and only a fixed set of fields is read from its answer. It cannot change a duty, a checklist or a ceiling, and it sees only this project and your glossary
- One request at a time for each document. An answer that comes after the document moved on is kept, not used. After a restart a request that was out is shown as unclear and is not repeated without a person
- Ceilings in dollars need the price of your provider, because nobody else knows it. Before sending, the highest possible cost is calculated from a cautious guess of the length. Your provider's invoice is what counts
- What a model writes can be wrong. Read it before you sign
- The documents a seat builds on are sent to the provider you connect. Names and email addresses of members are not added, but texts are sent as you wrote them

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

Independent project. Not affiliated with, endorsed by or connected to MetaGPT or its authors. MetaGPT is mentioned only to describe the kind of software. No code, design or content of it is used.


## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
