import { useState } from 'react'
import { Markdown } from '../../components/docs/Markdown'
import { Seo } from '../../components/Seo'

// Getting Started is authored as markdown so it renders with the same prose,
// code-copy, and highlighting as every other doc. The language tabs show the
// same call as curl/fetch and via each published SDK. The SDK snippets are the
// runnable examples from sdks/<lang>/examples (P-087) — keep the two in sync so
// a reader can paste either one.

type Tab = { id: string; label: string; ready: boolean; body: string }

const TABS: Tab[] = [
  {
    id: 'curl',
    label: 'cURL',
    ready: true,
    body: `### Authenticate

\`\`\`bash
# Exchange credentials for an access token
curl -X POST https://your-host/api/v1/auth/login \\
  -H 'Content-Type: application/json' \\
  -d '{"email":"you@example.com","password":"••••••••"}'
# -> { "access_token": "eyJ…", "refresh_token": "…", "user": { … } }
\`\`\`

### Call a capability

\`\`\`bash
# inputs are keyed by the capability's input-contract field names
curl -X POST https://your-host/api/v1/predict/CAPABILITY_KEY \\
  -H 'Authorization: Bearer ACCESS_TOKEN' \\
  -H 'Content-Type: application/json' \\
  -d '{"inputs":{"age":30,"income":50000}}'
# -> { "data": { "capability_id": "…", "outputs": { "prediction": "yes" } } }
\`\`\`

You can also authenticate with a long-lived **API token**
(\`aif_<8hex>.<32hex>\`) in the same \`Authorization: Bearer\` header — create one
under **API Tokens** in the account menu.`,
  },
  {
    id: 'fetch',
    label: 'JavaScript',
    ready: true,
    body: `\`\`\`javascript
const base = '/api/v1' // same-origin from the SPA; use https://your-host/api/v1 elsewhere

// 1. Authenticate
const auth = await fetch(\`\${base}/auth/login\`, {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email, password }),
}).then((r) => r.json())

// 2. Call a capability
const result = await fetch(\`\${base}/predict/\${capabilityKey}\`, {
  method: 'POST',
  headers: {
    Authorization: \`Bearer \${auth.access_token}\`,
    'Content-Type': 'application/json',
  },
  body: JSON.stringify({ inputs: { age: 30, income: 50000 } }),
}).then((r) => r.json())

console.log(result.data.outputs)
\`\`\``,
  },
  {
    id: 'python',
    label: 'Python SDK',
    ready: true,
    body: `The **Python SDK** is a thin, zero-dependency wrapper over the same endpoints.

\`\`\`bash
pip install aiforge
\`\`\`

\`\`\`python
from aiforge import Client

# Authenticate with a long-lived API token (aif_<8hex>.<32hex>)...
client = Client(base_url="https://your-host", token="aif_ab12cd34.<secret>")

# ...or exchange credentials (stores the access token on the client):
client = Client(base_url="https://your-host")
client.login("you@example.com", "••••••••")

result = client.predict("CAPABILITY_KEY", inputs={"age": 30, "income": 50000})
print(result.outputs)  # -> {"prediction": "yes"}
\`\`\`

A non-2xx response raises \`aiforge.APIError\` carrying the standard
\`code\` / \`message\` / \`request_id\` / \`details\`.`,
  },
  {
    id: 'typescript',
    label: 'TypeScript SDK',
    ready: true,
    body: `The **TypeScript SDK** (\`@pradra/sdk\`) is the reference client: predictions, streaming,\nagent runs, conversations, RAG — and the only one that can also *serve* your own\ntools. Step-by-step guides: [SDK & integration](/docs/100-sdk-overview).

\`\`\`bash
npm install @pradra/sdk
\`\`\`

\`\`\`ts
import { Pradra } from '@pradra/sdk'

// Authenticate with a long-lived API token (aif_<8hex>.<32hex>)...
const client = new Pradra({ baseUrl: 'https://your-host', apiKey: 'aif_ab12cd34.<secret>' })

// ...or exchange credentials (stores the access token on the client):
const client2 = new Pradra({ baseUrl: 'https://your-host' })
await client2.login('you@example.com', '••••••••')

const result = await client.predict('CAPABILITY_KEY', { age: 30, income: 50000 })
console.log(result.outputs) // { prediction: 'yes' }
\`\`\`

A non-2xx response throws \`ApiError\` (\`status\`, \`code\`, \`requestId\`, \`details\`).`,
  },
  {
    id: 'go',
    label: 'Go SDK',
    ready: true,
    body: `The **Go SDK** is a stdlib-only client over the same endpoints.

\`\`\`bash
go get github.com/aiforge/aiforge-go
\`\`\`

\`\`\`go
import "github.com/aiforge/aiforge-go"

// Authenticate with a long-lived API token (aif_<8hex>.<32hex>)...
client := aiforge.New("https://your-host", aiforge.WithToken("aif_ab12cd34.<secret>"))

// ...or exchange credentials (stores the access token on the client):
client := aiforge.New("https://your-host")
client.Login(ctx, "you@example.com", "••••••••")

res, err := client.Predict(ctx, "CAPABILITY_KEY", map[string]any{"age": 30, "income": 50000})
if err != nil {
    // A non-2xx response is an *aiforge.APIError (Status, Code, RequestID, Details).
}
fmt.Println(res.Outputs) // map[prediction:yes]
\`\`\``,
  },
]

export function GettingStartedPage() {
  const [active, setActive] = useState('curl')
  const tab = TABS.find((t) => t.id === active)!

  return (
    <div className="pb-16">
      <Seo
        title="SDKs & API clients"
        description="Integrate Pradra Studio predictions into your app with the Python, TypeScript, or Go SDK — authenticate, then POST inputs to a deployed capability's REST endpoint."
        path="/docs/sdk"
        type="article"
      />
      <h1 className="text-heading-2">SDKs &amp; API clients</h1>
      <p className="text-muted-foreground mt-1 text-sm">
        The same first call, five ways. You don&rsquo;t need an SDK to use Pradra Studio — the
        Studio UI covers the whole lifecycle — so reach for a client when you integrate into your
        own application. For the step-by-step track (your own tools, conversations, streaming,
        retrieval) start at{' '}
        <a href="/docs/100-sdk-overview" className="text-link hover:underline">
          SDK &amp; integration
        </a>
        ; for the complete HTTP surface, the{' '}
        <a href="/docs/api" className="text-link hover:underline">
          API Reference
        </a>
        .
      </p>

      <div className="border-border mt-6 mb-2 flex flex-wrap gap-1 border-b">
        {TABS.map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => setActive(t.id)}
            className={`-mb-px border-b-2 px-3 py-2 text-sm transition-colors ${
              active === t.id
                ? 'border-primary text-foreground font-medium'
                : 'text-muted-foreground hover:text-foreground border-transparent'
            }`}
          >
            {t.label}
            {!t.ready ? (
              <span className="bg-muted text-muted-foreground ml-1.5 rounded px-1 py-0.5 text-[10px]">
                soon
              </span>
            ) : null}
          </button>
        ))}
      </div>

      <Markdown content={tab.body} />
    </div>
  )
}
