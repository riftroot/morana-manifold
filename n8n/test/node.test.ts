import { describe, expect, it } from "vitest";
import { buildRequest } from "../nodes/MoranaManifoldResearch/buildRequest";
import { MoranaManifoldResearch } from "../nodes/MoranaManifoldResearch/MoranaManifoldResearch.node";
import { MoranaManifoldApi } from "../credentials/MoranaManifoldApi.credentials";
import pkg from "../package.json";

describe("buildRequest", () => {
  it("research posts the trimmed question to /v1/research on the default URL", () => {
    expect(buildRequest("research", undefined, "  why?  ")).toEqual({ method: "POST", url: "https://moranamanifold.com/v1/research", json: true, body: { question: "why?" } });
  });
  it("credits gets /v1/credits", () => {
    expect(buildRequest("credits", "", undefined)).toEqual({ method: "GET", url: "https://moranamanifold.com/v1/credits", json: true });
  });
  it("the base URL is overridable and a trailing slash is dropped", () => {
    expect(buildRequest("credits", "https://staging.example.test//", undefined).url).toBe("https://staging.example.test/v1/credits");
  });
  it("known-bad: an empty question is refused", () => {
    expect(() => buildRequest("research", undefined, "   ")).toThrow(/must not be empty/);
  });
  it("known-bad: a question over 8000 characters is refused", () => {
    expect(() => buildRequest("research", undefined, "x".repeat(8001))).toThrow(/at most 8000/);
  });
  it("known-bad: an unknown operation and a non-http base URL are refused", () => {
    expect(() => buildRequest("delete", undefined, "q")).toThrow(/Unknown operation/);
    expect(() => buildRequest("credits", "ftp://x.test", undefined)).toThrow(/Base URL/);
  });
});

function fakeContext(params: Record<string, unknown>[], creds: Record<string, unknown>, respond: (req: unknown) => unknown, continueOnFail = false) {
  const sent: unknown[] = [];
  const ctx = {
    getInputData: () => params.map(() => ({ json: {} })),
    getCredentials: async () => creds,
    getNodeParameter: (name: string, i: number) => params[i][name],
    continueOnFail: () => continueOnFail,
    getNode: () => ({ name: "Morana Manifold Research" }),
    helpers: {
      httpRequestWithAuthentication: async (cred: string, req: unknown) => {
        sent.push({ cred, req });
        return respond(req);
      },
    },
  };
  return { ctx, sent };
}

describe("node execute (no network)", () => {
  it("sends the built request through the credential and returns the answer", async () => {
    const { ctx, sent } = fakeContext([{ operation: "research", question: "why?" }], { baseUrl: "https://x.test" }, () => ({ ok: true, answer: "because", credits: 4 }));
    const [out] = await new MoranaManifoldResearch().execute.call(ctx as never);
    expect(sent).toEqual([{ cred: "moranaManifoldApi", req: { method: "POST", url: "https://x.test/v1/research", json: true, body: { question: "why?" } } }]);
    expect(out[0].json).toEqual({ ok: true, answer: "because", credits: 4 });
  });
  it("credits needs no question", async () => {
    const { ctx, sent } = fakeContext([{ operation: "credits" }], {}, () => ({ ok: true, balance: 7 }));
    await new MoranaManifoldResearch().execute.call(ctx as never);
    expect((sent[0] as { req: { url: string } }).req.url).toBe("https://moranamanifold.com/v1/credits");
  });
  it("known-bad: a failing call throws, or becomes an error item when continue on fail is set", async () => {
    const boom = () => { throw Object.assign(new Error("402 no_credits"), { httpCode: "402" }); };
    await expect(new MoranaManifoldResearch().execute.call(fakeContext([{ operation: "research", question: "q" }], {}, boom).ctx as never)).rejects.toThrow();
    const [out] = await new MoranaManifoldResearch().execute.call(fakeContext([{ operation: "research", question: "q" }], {}, boom, true).ctx as never);
    expect(out[0].json).toEqual({ error: "402 no_credits" });
  });
});

describe("package and credential", () => {
  it("the credential adds the licence key as a Bearer header", () => {
    const c = new MoranaManifoldApi();
    expect(c.authenticate).toMatchObject({ properties: { headers: { Authorization: "=Bearer {{$credentials.licenceKey}}" } } });
    expect(c.properties.map((p) => p.name)).toEqual(["licenceKey", "baseUrl"]);
    expect(c.displayName).toBe("Morana Manifold API");
  });
  it("the package registers the credential and the node in the community layout", () => {
    expect(pkg.name).toBe("n8n-nodes-morana-manifold");
    expect(pkg.keywords).toContain("n8n-community-node-package");
    expect(pkg.n8n.credentials).toEqual(["dist/credentials/MoranaManifoldApi.credentials.js"]);
    expect(pkg.n8n.nodes).toEqual(["dist/nodes/MoranaManifoldResearch/MoranaManifoldResearch.node.js"]);
  });
  it("the package carries what n8n verification reads", () => {
    expect(pkg.license).toBe("MIT");
    expect(pkg.repository.directory).toBe("n8n");
    expect("dependencies" in pkg).toBe(false);
  });
  it("no buyer-facing text names internal products", () => {
    const text = JSON.stringify([new MoranaManifoldResearch().description, new MoranaManifoldApi()]);
    for (const w of ["Mini", "Master", "Conductor", "bifrost"]) expect(text).not.toContain(w);
  });
});
