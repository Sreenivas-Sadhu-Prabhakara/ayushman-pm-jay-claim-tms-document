# PM-JAY Claim & TMS Document Packager

A claim workspace for small hospitals empanelled under **Ayushman Bharat PM-JAY**. It prices each case's packages from your State's own HBP 2022 list, builds the pre-auth and final-claim document checklists, tracks each case from pre-auth through query, approval and claim to payment, and flags every turnaround that has run out. The aim is that nothing goes up incomplete and no query sits unanswered.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), open-source software for micro and small businesses in India and the Philippines. Explainer page: `docs/index.html`.

## What it does

- **Package and rate.** You load your SHA's package list as a CSV, with the date it takes effect from. Codes are matched without case, spaces or punctuation (`SG 039-A` is `sg039a`); a code not in the list is refused, with look-alikes shown. Each case keeps a copy of the packages and rates it was priced at, and of the pricing rule in force at the time. Loading a newer list never re-prices a case on its own: before the new list is saved, the tool names every open case whose rate, documents, type or reservation would differ.
- **Expected amount.** It applies the multiple-surgery rule (100% / 50% / 25%) and an optional incentive, in integer paise, rounding each line and the incentive half up to the paisa. If the list does not say whether packages are surgical or medical and there is more than one, or a surgical and a medical package are booked together, it says "cannot state" rather than give a total. The amount is stamped DRAFT while any pricing figure is unconfirmed.
- **Document checklists.** Pre-auth and claim checklists combine your general list (editable) with each package's own documents from your list, and add the implant invoice for an implant package. A package's own items are keyed to its code, so changing the package leaves them unticked instead of carrying a tick for a different operation's papers. A package whose row lists no documents gives "ready, but check", never plain "ready". A package reserved for public hospitals is a problem for a private hospital, or for one whose type is not set. Each submission records what the checklist showed at that moment.
- **Case tracking.** Pre-auth submitted → query → answered → approved/rejected → discharged → claim submitted → query → answered → approved/rejected → paid, or closed. Every entry has the time it happened on TMS (typed, or "now" taken at the moment of recording) and the time it was recorded. Entries are never edited or deleted; a wrong one is voided with a reason, and stays in the history marked. Where the case stands is worked out by replaying the entries in the order they happened, so an entry recorded late gives the same clocks as one recorded on time.
- **SLA flags.** The payer's pre-auth clock in working hours, paused while a query is with the hospital; the hospital's reply to an open query; the claim upload after discharge, with the reduction each late day costs and the last admissible day; the payer's claim turnaround (15 or 30 days for portability); approved-but-unpaid; and a payment recorded below the approved amount, which keeps the case open until it is closed with a reason. A clock whose figure is not set says "cannot be judged". An open query always shows, with its age, even when no reply limit is set.
- **Exports.** A case-list CSV (`pmjay-cases.csv`, no beneficiary IDs, formula-safe) and a printable case summary (the browser's print).

## Who it's for

Small hospitals and nursing homes treating PM-JAY or State-scheme beneficiaries through TMS, where one or two people handle every pre-auth and claim.

## The rules it implements

All figures live in one file, `internal/claims/params.go`. Each is editable in the tool, shown as unconfirmed until the operator confirms it, and confirmed as a value: changing it takes the confirmation away.

| Rule | Figure used (starting value) | Source | Checked |
|---|---|---|---|
| HBP 2022 is the national package list; States set their own rates and add packages | No codes or rates shipped; the operator loads the State's list with a version date | [PIB release PRID 2290623 (July 2026)](https://pib.gov.in/PressReleasePage.aspx?PRID=2290623), via this catalog's law check | 22 Dec 2026 (law check) |
| Pre-auth approval turnaround | 6 working hours | [CAG Report No. 11 of 2023, Ch. V, para 5.1.3](https://cag.gov.in/uploads/download_audit_report/2023/09_Chapter-V-064d22bab412c53.02505839.pdf), quoting the Claim Adjudication and Payment Manual | 29 Dec 2026 |
| Working hours for that clock | 11:00 to 18:00 IST, every calendar day | Same, para 5.1.3 (NHA's reply) | 29 Dec 2026 |
| Hospital's reply to a pre-auth query | 6 hours (counted as clock hours, which flags sooner; the report does not say working hours) | Same, para 5.1.3 | 29 Dec 2026 |
| Claim upload after discharge | 7 days | Same, para 5.5 | 29 Dec 2026 |
| Late upload reduction | 0.1% of the claim per day beyond the 7 days | Same, para 5.5 | 29 Dec 2026 |
| Last admissible upload | 45 days (private, with SHA CEO approval after 21 days); 60 days (public) | Same, para 5.5 (guidelines from October 2020) | 29 Dec 2026 |
| Claim decision turnaround | 15 days own State; 30 days portability | Same, para 5.1.2 | 29 Dec 2026 |
| Multiple surgery in one OT session | 100% / 50% / 25% | Same, Chapter V, footnote 24 | 29 Dec 2026 |
| Surgical and medical packages not booked together | No total stated, and the checklist shows a problem, when a case has both | Same, para 5.2 ("the Claim Adjudication Manual of PMJAY does not allow booking of surgical and medical packages at the same time") | 29 Dec 2026 (review) |
| Hospital's reply to a claim query | **Not set**: no source found. Shown as open with its age until the operator sets one | none (check current rules) | — |
| Incentive on the package amount | **Not set**: no source found; it depends on the hospital. Amount excludes it until set | none (check current rules) | — |
| Packages reserved for public hospitals | Read from the operator's list (`reserved_public` column). A 13 Oct 2026 memo proposed raising the reserved count from 23 to 112 from 1 Dec 2026; whether it took effect is not confirmed, so no list is built in | [newkerala.com report](https://www.newkerala.com/news/a/govt-plans-expand-pm-jay-packages-reserved-public-hospitals-617.htm), via this catalog's law check (one agent only) | 22 Dec 2026 |

The CAG report is a 2023 description of the manual, not the manual itself. SHAs contract their own turnaround times with their insurer or TPA, and the manual has been revised since. Confirm every figure with your SHA.

## Install and run

Needs Go 1.25 or newer. Standard library only.

```sh
go build
./ayushman-pm-jay-claim-tms-document -addr 127.0.0.1:8080 -data ./ayushman-pm-jay-claim-tms-document-data.json
```

Open `http://127.0.0.1:8080`. Tests: `gofmt -l . && go vet ./... && go test ./...`.

The CSV import layout is **this tool's own**, not a format published by NHA or any SHA. It is defined once, in `ListColumns` in `internal/claims/packages.go`, and shown on the Package list tab: `code`, `name`, `rate` (required); `specialty`, `type` (surgical/medical), `reserved_public`, `implant`, `preauth_docs`, `claim_docs` (documents separated by `;`). One bad row refuses the whole file, with every problem listed by row. A rate takes a comma only as a thousands separator (`1,25,000` or `125,000`); `80,50` is refused.

### Who can read your data

Everything is in the one JSON file named by `-data`, created with permissions `0600`: readable and writable only by the computer account that runs the tool. Anyone who can sign in as that account, any administrator of the machine, and anyone holding a backup copy can read it. It holds patients' names, hospital references and any beneficiary IDs you typed. Nothing is sent anywhere; the binary makes no outbound connection. Patient details are not written to the console log, and the CSV export leaves out beneficiary IDs and has a fixed filename. A damaged, empty or cut-off data file is refused at start-up, never opened as an empty book. The server answers only to an IP address or `localhost`, and takes changes only as JSON, so another web page cannot read or post to it.

## Scope and accuracy

- It does **not** connect to TMS, BIS or any NHA system, and files nothing. It knows only what you record; a query nobody typed in cannot be flagged.
- It does **not** choose a package clinically or check eligibility, the family wallet balance, emergency registration rules or enhancements. It does not model stand-alone packages. For medical with surgical it only flags the combination and states no total; it does not know any SHA's exceptions.
- All surgical packages on one case are treated as one OT session.
- "Ready" means every item on this tool's checklist is marked in hand. It does not mean TMS or the payer will accept the case, and the checklist is only as complete as your list and your general items.
- Working hours count every calendar day; there is no holiday list.
- The printed case summary is this tool's own working layout, not a TMS form.
- Related Open MSME tool: [ABHA-linked solo clinic EMR](https://sreenivas-sadhu-prabhakara.github.io/abha-linked-solo-clinic-emr/) for the clinical record.

MIT licence.
