/**
 * Minimal TypeScript SDK example — authenticate, then call a capability.
 *
 * Source of the "TypeScript SDK" tab in the docs portal's Getting Started page
 * (P-114). Keep it runnable so it can be pasted straight in.
 *
 *   npm install @aiforge/sdk
 */
import { Client } from "@aiforge/sdk";

const client = new Client({
  baseUrl: process.env.AIFORGE_HOST ?? "http://localhost:8080",
  // Or skip login and pass a long-lived API token instead:
  //   token: "aif_ab12cd34.<secret>",
});

await client.login(process.env.AIFORGE_EMAIL!, process.env.AIFORGE_PASSWORD!);

const result = await client.predict(
  process.env.AIFORGE_CAPABILITY ?? "CAPABILITY_KEY",
  { age: 30, income: 50000 },
);
console.log(result.outputs);
