/**
 * Pradra contract vocabulary, expressed as a compact TypeScript literal.
 *
 * A tool declares its arguments as a plain map:
 *
 * ```ts
 * input: { order_id: "integer", note: "string?" }   // "?" suffix = optional
 * ```
 *
 * which is both the wire contract Pradra validates against AND the source of
 * the handler's argument types — declared once, never drifting.
 *
 * WHY NOT ZOD (a deliberate deviation from the P-202 sketch). Pradra's contract
 * is `{name, type, required}` over a CLOSED whitelist of 14 types, validated
 * server-side at save (P-089). Turning a Zod schema back into that shape means
 * introspecting `_def`, which is private and reshaped between Zod 3 and 4 — a
 * hard dependency plus a version coupling, bought for a mapping that a literal
 * expresses exactly. The map above needs no dependency, cannot express a type
 * the platform would reject, and still infers handler types. A pre-built
 * contract object is accepted too, for anything generated elsewhere.
 */

/** The declared field types Pradra accepts (P-089 whitelist). */
export type FieldType =
  | "string"
  | "text"
  | "category"
  | "number"
  | "float"
  | "double"
  | "decimal"
  | "integer"
  | "int"
  | "boolean"
  | "bool"
  | "date"
  | "datetime"
  | "timestamp";

/** A field type, optionally suffixed with `?` to mark it not required. */
export type FieldSpec = FieldType | `${FieldType}?`;

/** A tool's fields, keyed by field name. */
export type FieldMap = Record<string, FieldSpec>;

/** The wire shape Pradra stores and validates against. */
export interface ContractField {
  name: string;
  type: FieldType;
  required: boolean;
}
export interface InputContract {
  inputs: ContractField[];
}
export interface OutputContract {
  outputs: ContractField[];
}

const FIELD_TYPES: readonly FieldType[] = [
  "string",
  "text",
  "category",
  "number",
  "float",
  "double",
  "decimal",
  "integer",
  "int",
  "boolean",
  "bool",
  "date",
  "datetime",
  "timestamp",
];

// ── type-level inference ─────────────────────────────────────────────────────

type StripOptional<S extends string> = S extends `${infer B}?` ? B : S;
type IsOptional<S extends string> = S extends `${string}?` ? true : false;

/**
 * Temporal types arrive as strings and are canonicalized to RFC3339 UTC by the
 * platform before a handler ever sees them (P-089), so `string` is the honest
 * TypeScript type — not `Date`.
 */
type BaseType<S extends string> = S extends
  | "string"
  | "text"
  | "category"
  | "date"
  | "datetime"
  | "timestamp"
  ? string
  : S extends "number" | "float" | "double" | "decimal" | "integer" | "int"
    ? number
    : S extends "boolean" | "bool"
      ? boolean
      : never;

/** The handler argument object implied by a FieldMap. */
export type InferArgs<M extends FieldMap> = {
  [K in keyof M as IsOptional<M[K]> extends true ? never : K]: BaseType<
    StripOptional<M[K]>
  >;
} & {
  [K in keyof M as IsOptional<M[K]> extends true ? K : never]?: BaseType<
    StripOptional<M[K]>
  >;
};

// ── runtime conversion ───────────────────────────────────────────────────────

/** Thrown when a tool declaration is malformed. */
export class ContractError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ContractError";
  }
}

/** True when the value is already a built input contract. */
function isInputContract(v: unknown): v is InputContract {
  return (
    typeof v === "object" &&
    v !== null &&
    Array.isArray((v as { inputs?: unknown }).inputs)
  );
}

/** True when the value is already a built output contract. */
function isOutputContract(v: unknown): v is OutputContract {
  return (
    typeof v === "object" &&
    v !== null &&
    Array.isArray((v as { outputs?: unknown }).outputs)
  );
}

function toFields(map: FieldMap, where: string): ContractField[] {
  return Object.entries(map).map(([name, spec]) => {
    if (typeof spec !== "string") {
      throw new ContractError(
        `${where}.${name}: expected a field type string, got ${typeof spec}`,
      );
    }
    const required = !spec.endsWith("?");
    const type = (required ? spec : spec.slice(0, -1)) as FieldType;
    // Fail here — at definition time, before the worker ever connects — rather
    // than letting the platform reject the manifest mid-deploy.
    if (!FIELD_TYPES.includes(type)) {
      throw new ContractError(
        `${where}.${name}: "${type}" is not a Pradra field type. ` +
          `Valid: ${FIELD_TYPES.join(", ")} (suffix with "?" for optional).`,
      );
    }
    return { name, type, required };
  });
}

/** Build (or pass through) a tool's input contract. */
export function toInputContract(
  spec: FieldMap | InputContract | undefined,
  where = "input",
): InputContract {
  if (spec === undefined) return { inputs: [] };
  if (isInputContract(spec)) return spec;
  return { inputs: toFields(spec, where) };
}

/** Build (or pass through) a tool's output contract. */
export function toOutputContract(
  spec: FieldMap | OutputContract | undefined,
  where = "output",
): OutputContract {
  if (spec === undefined) return { outputs: [] };
  if (isOutputContract(spec)) return spec;
  return { outputs: toFields(spec, where) };
}
