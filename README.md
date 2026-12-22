# Cooler and Display Asset Tracker

Knows which shop holds each cooler, freezer, rack and display that a brand has lent out. For drinks, ice cream, snack and other consumer brands, their field staff, depots and technicians.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by unit tests and by an automated run
through its pages, forms, file import and API with test data. It has not been used in production, and the barcodes were not tested with a real scanner: print one label and scan it first.

## Features

- **One place for each asset**: in a shop, in a depot, in transit, missing or scrapped, with every earlier place and its dates.
- **Tags and labels**: printable labels with a Code 39 barcode. A scanner opens the asset or its check form.
- **Moves**: plan, load, arrive or fail. Loading asks for the tag again, so that the right asset leaves. A shop delivery needs a receiver and the number of the loan agreement.
- **Handover note** to print, with your own text.
- **Checks in shops**: seen or not, working, temperature, share of own goods, condition.
- **Findings**: an asset in the wrong shop, or not there, waits for a manager to book it, keep the record or report it missing.
- **Repairs**: from the report to the cost. A warm or broken cooler opens a repair by itself.
- **Shops that close**: the overview asks to collect their equipment in time.
- **Use in shops**: average sales against the target of the equipment, the weakest shops first.
- **Fleet and cost**: places, time in shops, book value, faults and repair cost by type.
- **CSV import** of shops, assets and sales, CSV export of all lists, and a JSON API.

## How it works

1. A manager enters the owner, the days between checks, the types and the depots.
2. The manager imports shops and assets. Each asset names the code of the place where it stands now.
3. Print the labels under Assets, Labels, and stick them on.
4. Staff plan moves, load and deliver assets, and scan the tag on every visit.
5. A manager settles findings, follows overdue checks and moves equipment out of weak shops.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later and nothing else.

    go run .

Open http://127.0.0.1:8144 and enter the setup code printed in the terminal.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `127.0.0.1:8144` | listen address |
| `DATA_DIR` | `data` | data folder; one running copy per folder |
| `TLS_CERT`, `TLS_KEY` | – | serve HTTPS |
| `COOKIE_SECURE` | – | set to `true` behind an HTTPS proxy |

## Import files

The first line names the columns, separated by commas or semicolons. One wrong line stops the whole import.

| File | Needed | Optional |
|---|---|---|
| Shops | code | name (needed for a new shop), address, area, contact, phone |
| Assets | tag, type, place | serial, bought, price, condition, note |
| Sales | shop, month, cases | – |

    tag,type,place,serial,bought,price,condition
    CK-0001,CK-400,S-100,SN-88121,2024-05-02,640.00,Good

## Rules and formulas

- A place changes only by a move, by a settled finding, by booking a missing asset into a depot, or by writing it off.
- An asset has one unfinished move at most. It cannot go to a shop with an open repair, in the condition “Not usable”, or when the shop has closed.
- A shop or depot cannot be made inactive while assets are there or on the way.
- Next check = the later of last seen and arrival + days between checks.
- Next service = last service, or purchase, or first record + months between services.
- Too warm = measured temperature above the highest one of the type. Foreign goods = own goods below the share in the settings.
- Book value = price × (1 − days since purchase ÷ (years of depreciation × 365.25)), at least 0, in whole cents. It is a guide and not your accounts.
- Average sales = cases of the last 3 full months ÷ months with a number. A missing month is not a zero.
- Reached = average sales ÷ sum of the targets of all assets in the shop. Weak is below 50%.
- Time in shops = days in shops ÷ recorded days, over the last 90 days.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Overview | `/dashboard` | Reader |
| Scan a tag | `/scan` | Reader |
| Assets | `/equipment` | Reader |
| Shops | `/shops` | Reader |
| Moves | `/moves` | Reader |
| Checks | `/checks` | Reader |
| Repairs | `/repairs` | Reader |
| Use in shops | `/use` | Reader |
| Fleet and cost | `/fleet` | Reader |
| Types and depots | `/types` | Reader |
| Settings | `/settings` | Equipment manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
|---|---|
| Reader | see all lists and reports, without contacts of shops and names of receivers |
| Field and depot staff | also shops, moves, checks, repairs and sales |
| Equipment manager | also assets, findings, write-offs, types, depots, imports, settings and erasing personal data |
| Administrator | also users, API tokens, audit trail, backup |

## Personal data

A shop may have a contact and a phone number, and a delivery has the name of the receiver. “Erase” on the page of a shop removes them, also from the files on disk. Backups you made earlier still hold them. Do not type names into notes: the erase function does not search free text.

## API

Create a token under API tokens. Checks and sales need a token for field staff.

    TOKEN=...
    BASE=http://127.0.0.1:8144/api/v1

    # what stands in a shop
    curl "$BASE/assets?shop=S-100" -H "Authorization: Bearer $TOKEN"

    # where is this asset
    curl "$BASE/asset?tag=CK-0001" -H "Authorization: Bearer $TOKEN"

    # a check from a visit application
    curl $BASE/checks -H "Authorization: Bearer $TOKEN" \
      -d '{"tag":"CK-0001","shop":"S-100","temperature":4.5,"own_goods":95}'

    # sales as CSV
    curl $BASE/sales -H "Authorization: Bearer $TOKEN" --data-binary @sales.csv

`assets` also takes `state` (outlet, depot, transit, missing, scrapped) and `q`. A check takes `result` (seen, not found), `working`, `condition` and `note` too. An error has the status 422 and a sentence in `error`.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/assets` | Reader |
| GET | `/api/v1/asset` | Reader |
| POST | `/api/v1/checks` | Field and depot staff |
| POST | `/api/v1/sales` | Field and depot staff |
<!-- /endpoints -->

## Limits

- It needs a connection: there is no offline mode for visits, and no reading of barcodes with the camera of a phone.
- No GPS, no sensors and no map. A place is what people book and check.
- No photos and no signature on the screen. The printed note is signed on paper.
- Deposits are recorded at the delivery. Paying them back, invoices and accounts are not included.
- The text of the loan agreement is yours. Have it checked by a lawyer.
- No email.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
