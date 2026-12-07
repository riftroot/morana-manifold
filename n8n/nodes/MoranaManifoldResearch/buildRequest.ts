// The HTTP request each operation makes, built without the network so it can be tested on its own.
// The licence key is added by the credential's authenticate step, not here.
export const DEFAULT_BASE_URL = "https://manifold.riftroot.com";
export const MAX_QUESTION_CHARS = 8000;

export type Operation = "research" | "credits";

export interface BuiltRequest {
  method: "GET" | "POST";
  url: string;
  json: true;
  body?: { question: string };
}

export function buildRequest(operation: string, baseUrl: string | undefined, question?: string): BuiltRequest {
  const base = (baseUrl && baseUrl.trim() !== "" ? baseUrl.trim() : DEFAULT_BASE_URL).replace(/\/+$/, "");
  if (!/^https?:\/\//.test(base)) throw new Error(`Base URL must start with https:// (got "${base}")`);
  if (operation === "research") {
    const q = (question ?? "").trim();
    if (q === "") throw new Error("Question must not be empty");
    if (q.length > MAX_QUESTION_CHARS) throw new Error(`Question must be at most ${MAX_QUESTION_CHARS} characters (got ${q.length})`);
    return { method: "POST", url: `${base}/v1/research`, json: true, body: { question: q } };
  }
  if (operation === "credits") return { method: "GET", url: `${base}/v1/credits`, json: true };
  throw new Error(`Unknown operation "${operation}"`);
}
