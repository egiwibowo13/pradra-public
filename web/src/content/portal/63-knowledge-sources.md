# Knowledge sources

A language model only knows what it was trained on. A **knowledge source**
lets a generative capability answer from *your* documents — policies, product
manuals, past cases — by retrieving the most relevant passages and giving them
to the model as context. The pattern is known as retrieval-augmented
generation (RAG).

```mermaid
flowchart LR
  subgraph Ingest["Ingest (once per version)"]
    DOC[Files or text] --> EX[Extract text] --> CH[Chunk] --> PII[PII scan] --> EMB[Embed & store]
  end
  subgraph Serve["Every request"]
    Q[User question] --> RET[Retrieve best chunks]
    RET --> LLM[Model answers with context]
  end
  EMB -.indexed chunks.-> RET
```

## Getting documents in

Upload a file, or send text directly:

| Format | Notes |
| --- | --- |
| `.pdf` | Text layer extracted, page by page. |
| `.txt`, `.md` | Taken as-is. |
| `.csv` | Rows are read as text. |

Anything else is **refused immediately, with a reason** — before the source
starts ingesting, so you get an actionable message instead of a job that fails
minutes later. The decision is made from the file's *bytes*, not its name: a
`.docx` renamed to `.pdf` is still refused, and so is a file whose extension
says text but whose contents are binary.

### Scanned PDFs are flagged, not silently indexed

A PDF that is a photograph of a page has no text layer. Rather than embedding a
handful of stray characters and appearing to work, such a document is marked
**flagged** with the reason and **nothing is embedded from it**. That is the
whole point: a source that quietly indexed empty pages would answer "I don't
know" forever, and nobody would be able to see why. (Optical character
recognition is not performed — this makes its absence visible instead of
invisible.)

Only a *PII* flag is a human's to accept. An unreadable document cannot be
acknowledged into service; replace it with one that has a text layer.

```ts
await pradra.knowledge.ingest(sourceId, {
  filename: "warranty-policy.pdf",
  content: fileBytes,
});
```

## Versioned, like everything else

Knowledge sources live in your workspace and are **versioned**: re-ingesting
updated documents writes a fresh version, and a capability **pins the exact
version it retrieves from**. Updating the source never silently changes what a
deployed capability answers — you re-pin deliberately, and can point back just
as easily.

## The PII safeguard

During ingest, a deterministic scan looks for personally identifiable
information (emails, phone numbers, card-like numbers). A source with findings
is marked **flagged** and **cannot be retrieved from** until a person reviews
and acknowledges it. Only the counts are recorded — the matched text itself is
never stored in the findings.

## Finding the right passage

Retrieval compares meaning: your question is embedded and the closest passages
win. That works well for "what is the warranty period?" and badly for
`P1042` — a part number, an SKU, an error code. Meaning-based search has no
opinion about a token it has never seen, and the passage that literally
contains it can lose to one that merely sounds related.

Turn on **hybrid** retrieval and a keyword pass runs alongside the meaning
pass, so an exact rare token surfaces the page that actually contains it. Rare
identifiers are exactly the case where being *nearly* right is useless.

**Neighbour context** is the companion setting: a procedure split across three
chunks loses its steps when only the middle one matches. With a context window,
the passages immediately around each match come along, in reading order.

Both are off by default, so a capability configured before these existed keeps
returning exactly what it did.

## Citations

Passages from uploaded files are labelled with their document and page —
`[warranty-policy.pdf - Page 4]` — so "where did that come from?" has an
answer you can open. A source with no pages (a text file, pasted text) is cited
by title alone; a page number is never invented for a document that has none.

The original file is kept, so a citation can be followed back to the document
it came from rather than only to the fragment.

## Retrieved context is data, not instructions

Passages retrieved from your documents are handed to the model explicitly
framed as reference material — they fill a context slot in the prompt, they do
not become instructions. A malicious sentence inside an ingested PDF cannot
steer the model the way the prompt does. Retrieved text also passes through
the [content filter](62-generative-evaluation.md) like any other input.

A passage that reads like an attempt to issue instructions is dropped — and
the model is **told that something was withheld**, with a count. A silent drop
would be indistinguishable from the document simply having nothing to say, and
the model would answer from nothing just as confidently.

Every answer records **which chunks it used**, so "why did it say that?" has
an inspectable answer in the prediction history.

## Working with knowledge sources in the Studio

1. Go to **Knowledge sources** in the sidebar. Create one: name it, pick the
   embedding model, set the chunking parameters (the defaults are sensible),
   and choose whether to scan for PII.
2. **Ingest** content — upload a file or paste text. Ingestion runs in the
   background; the row shows *ingesting*, then *ready* — or *flagged*, either
   because the PII scan found something (review, then **Acknowledge**) or
   because a document had no readable text (replace it).
3. Open the generative capability in **AI Studio** → **Retrieval** tab: bind
   the source (at its pinned version), set how many chunks to retrieve, the
   minimum relevance score, and whether to use hybrid search and neighbour
   context.
4. From then on, every prediction for that capability retrieves first and
   answers with your documents in hand.

An [agent](71-agents.md) can also be granted document search as a tool, and
your own application can query a source directly:

```ts
const { hits } = await pradra.knowledge.search(sourceId, "P1042 torque spec", {
  hybrid: true,
});
```

Search is always scoped to the source you name. It is never widened when
nothing matches — presenting another document's passage as this one's is a
failure you cannot see in the answer.

## Next

- Whose answers these become: [AI Studio](60-ai-studio.md).
- Teach the model itself: [Fine-tuning](64-fine-tuning.md).
- Search from your own product: [Documents & retrieval](104-sdk-knowledge.md).
