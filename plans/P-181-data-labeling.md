# P-181 — Data Labeling Workflows

- Milestone: M15
- Status: Deferred
- Dependencies: P-063, P-032
- Doc Ref: docs/future/08-other-ideas.md
- Started: -
- Finished: -

## Goal
Labeling task atas sampel prediction history / dataset rows; label jadi eval set (akurasi live) dan dataset version baru (retraining) — menutup feedback loop.

## Scope
In:
- labeling task: sampel rows + label schema dari output contract capability
- assignment, progress, inter-annotator agreement
- label versioned + lineage
- output: (a) eval dataset untuk quality monitoring docs/16, (b) dataset version untuk retraining P-083
- FE labeling queue sederhana
Out:
- anotasi image/audio (tabular/teks dulu)
- labeling vendor eksternal

## Tasks
- [ ] skema task/assignment/labels
- [ ] sampling dari prediction history
- [ ] agreement metric + resolusi konflik
- [ ] export ke eval set & dataset version
- [ ] FE queue + form label
- [ ] tests

## Acceptance Criteria
- [ ] label set bisa dipakai evaluasi akurasi live deployment
- [ ] label set bisa jadi dataset version yang memicu retraining normal

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
