# P-086 — CLI

- Milestone: M8
- Status: Deferred
- Dependencies: API stable
- Doc Ref: docs/28-technology-stack.md
- Started: -
- Finished: -

## Goal
Go CLI single binary yang membungkus REST API Pradra Studio.

## Scope
In:
- cobra/cli structure
- config file (token, endpoint)
- commands: login, solutions, capabilities, datasets, jobs, models, deployments, predictions
- wraps REST API
Out:
- shell completion lanjutan

## Tasks
- [ ] project scaffold (Go + cobra)
- [ ] commands (login, solutions, capabilities, datasets, jobs, models, deployments, predictions)
- [ ] config file (token, endpoint)
- [ ] tests
- [ ] release pipeline (homebrew/binary)

## Acceptance Criteria
- [ ] `aiforge datasets upload` berfungsi
- [ ] `aiforge jobs list` berfungsi
- [ ] auth via token

## Notes
Release via goreleaser; binary untuk linux/mac/windows.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |