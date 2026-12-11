# plans/ — Detail File Konvensi

Setiap file di folder ini adalah detail satu plan dengan format nama `P-XXX-slug.md`.

## Template File Plan

```markdown
# P-XXX — <Title>

- Milestone: M?
- Status: TODO | DOING | DONE | BLOCKED
- Dependencies: P-XXX, P-XXX
- Doc Ref: docs/NN-*.md
- Started: -
- Finished: -

## Goal
<1-2 kalimat tujuan>

## Scope
In:
- ...
Out:
- ...

## Tasks
- [ ] ...

## Acceptance Criteria
- [ ] ...

## Notes
<opsional: keputusan, tradeoff>

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
```

## Aturan

* Ubah `Status` di file plan dan di `PLAN.md` tabel master bersamaan.
* Saat `DONE`: semua `Tasks` & `Acceptance Criteria` tercentang, isi `Finished`, tambahkan baris di `PLAN.md` → `## Changelog`, update `Done` count di dashboard.
* Jangan mengubah scope plan yang sudah `DONE`; buat plan baru jika perlu perluasan.