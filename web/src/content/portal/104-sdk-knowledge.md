# Documents & retrieval

Give a capability your own documents to answer from — policies, manuals, past
cases — set up entirely from code, so it runs on every deploy instead of being
clicked once and forgotten.

## Step 1 — Have an embedding model registered

Retrieval needs an embedding adapter. Register one once (or reuse the one your
organization already has):

```ts
const adapter = await pradra.modelAdapters.create({
  name: "openai-embeddings",
  provider: "openai",
  modelIdentifier: "text-embedding-3-small",  // the EXACT identifier — it anchors lineage
  apiKey: process.env.OPENAI_API_KEY!,        // sealed server-side, never returned
});
```

## Step 2 — Create the source, idempotently

```ts
const source = await pradra.knowledge.upsert({
  workspaceId,
  name: "support-policies",
  adapterId: adapter.id as string,
  chunkSize: 1200,
  chunkOverlap: 150,
  piiScanEnabled: true,
});
```

`upsert` exists because code-first setup runs on **every** deploy. `create`
would fail the second time, and a deploy script that fails on its second run is
a deploy script nobody keeps.

## Step 3 — Ingest

```ts
// A file — the format is decided from its BYTES, not its name
await pradra.knowledge.ingest(source.id as string, {
  filename: "warranty-policy.pdf",
  content: await fs.readFile("warranty-policy.pdf"),
});

// Or plain text
await pradra.knowledge.ingest(source.id as string, "Returns are accepted within 30 days…");
```

Accepted: `.pdf` (text layer, page by page), `.txt`, `.md`, `.csv`. Anything
else is refused **immediately with a reason**, before the source starts
ingesting — so you get an actionable failure instead of a job that dies minutes
later. A `.docx` renamed to `.pdf` is still refused; so is a file whose
extension says text but whose bytes are binary.

Ingest is asynchronous. Poll until it settles:

```ts
let s = await pradra.knowledge.get(source.id as string);
while (s.status === "ingesting") {
  await new Promise((r) => setTimeout(r, 2000));
  s = await pradra.knowledge.get(source.id as string);
}
// "ready" | "flagged" | "failed"
```

### Two different reasons for `flagged`

**PII found.** The scan records counts only — the matched text is never
stored — and the source cannot be retrieved from until a person reviews and
acknowledges it in the Studio.

**No readable text.** A PDF that is a photograph of a page has no text layer.
Rather than embedding a handful of stray characters and appearing to work, it
is flagged and **nothing is embedded from it**. This one cannot be
acknowledged into service: acknowledging an unreadable document would mark
garbage as fit to answer from. Replace it with a file that has a text layer.
(No OCR is performed — this makes its absence visible rather than invisible.)

## Step 4 — Search it

```ts
const { hits, title, sourceVersion } = await pradra.knowledge.search(
  source.id as string,
  "P1042 torque spec",
  { hybrid: true, topK: 5 },
);

for (const h of hits) {
  console.log(h.citation, h.score, h.match, h.content);
  // citation -> "[warranty-policy.pdf - Page 4]"
  // match    -> "vector" | "lexical" | "neighbour"
}
```

`match` tells you *why* a passage was returned, which is what makes a
disappointing result debuggable rather than mysterious: a `lexical` hit means
the keyword pass found it, `neighbour` means it came along with an adjacent
match rather than matching itself.

**Turn on `hybrid` when your content contains identifiers.** Meaning-based
search has no opinion about a token it has never seen, so a part number, an
SKU or an error code can lose to a passage that merely sounds related. A
keyword pass alongside the meaning pass surfaces the page that literally
contains it. Rare identifiers are exactly the case where nearly-right is
useless.

`contextWindow` is the companion: a procedure split across three chunks loses
its steps when only the middle one matches, so the passages either side come
along, in reading order.

Search is always scoped to the source you name, and is **never widened when
nothing matches** — presenting another document's passage as this one's is a
failure you cannot see in the answer.

## Step 5 — Bind it to a capability

Binding is what makes every prediction retrieve first. Do it in the Studio —
AI Studio → the capability → **Retrieval** tab — choosing the source, the
pinned version, `top_k`, the minimum score, and whether to use hybrid search
and neighbour context.

The binding pins an **exact source version**. Re-ingesting writes a new version
and does not move a deployed capability; you re-pin deliberately, and can point
back just as easily.

**Checkpoint:** call `predict` and check the prediction history entry — it
records which chunks the answer used, so "why did it say that?" has an
inspectable answer.

## Step 6 — Or give it to an agent as a tool

An agent can search documents mid-loop instead of always retrieving up front.
Register a `native` tool with kind `knowledge_search` in **Agent tools**, with
the source id in its backing reference.

One gotcha that costs an afternoon: if you declare a `mode` field in that
tool's contract, mark it **`"required": false`**. Contract fields are required
by default, so a required `mode` turns every call the model makes without it
into an invalid-arguments violation.

The source is fixed in the tool's configuration, never a model argument — a
model-guessed source filter would silently return another document and report
it as yours.

## Citations

Passages from files are labelled with document and page —
`[warranty-policy.pdf - Page 4]` — and the original file is kept, so a citation
can be followed back to the document rather than only to the fragment. A source
with no pages is cited by title alone; a page number is never invented.

## Safety worth knowing about

Retrieved passages are handed to the model framed as reference **data**, not as
instructions, so a malicious sentence inside an ingested PDF cannot steer it
the way the prompt does. A passage that reads like an attempt to issue
instructions is dropped — and the model is **told something was withheld**,
with a count. A silent drop would be indistinguishable from the document having
nothing to say, and the model would answer from nothing just as confidently.

## Next

- The concepts: [Knowledge sources](63-knowledge-sources.md).
- Tools that read your live data instead of documents: [Serving your own tools](102-sdk-tools.md).
