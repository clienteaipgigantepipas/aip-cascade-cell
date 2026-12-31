// @vitest-environment node
import { SignJWT } from "jose";
import { beforeEach, describe, expect, it, vi } from "vitest";

const segredo = "segredo-de-teste-com-mais-de-32-bytes!!";

const capturado = vi.hoisted(() => ({ opcoes: undefined as unknown, handler: { GET: vi.fn(), POST: vi.fn() } }));

vi.mock("@upstash/blob", async (importar) => {
  const real = await importar<typeof import("@upstash/blob")>();
  return {
    ...real,
    Bucket: class {
      constructor(readonly cfg: unknown) {}
    },
    uploadHandler: (opcoes: unknown) => {
      capturado.opcoes = opcoes;
      return capturado.handler;
    },
  };
});

const { BlobError } = await import("@upstash/blob");
const { autenticarUpload } = await import("./uploadAuth");
const { handlerUpload, reiniciarHandler, PADRAO_NOME, MAX_BYTES } = await import("./upstashUploads");
const rota = await import("@/app/api/upload/route");

async function token(claims: Record<string, unknown>, alg = "HS256", chave = segredo, exp: string | number = "1h") {
  let j = new SignJWT(claims).setProtectedHeader({ alg }).setIssuedAt();
  if (exp !== "") j = j.setExpirationTime(exp);
  return j.sign(new TextEncoder().encode(chave));
}

const pedido = (auth?: string) => new Request("https://loja.test/api/upload", { method: "POST", headers: auth ? { authorization: auth } : {} });

describe("autenticarUpload", () => {
  beforeEach(() => vi.stubEnv("JWT_SECRET", segredo));

  it.each(["operador", "tecnico", "admin", ["visitante", "tecnico"]])("aceita papel %j", async (role) => {
    // Arrange
    const t = await token({ sub: "u-1", role });
    // Act + Assert
    await expect(autenticarUpload(pedido(`Bearer ${t}`))).resolves.toEqual({ userId: "u-1" });
  });

  it("recusa sem token, assinatura errada, HS512, sem exp, sem sub e papel errado", async () => {
    const casos: [string | undefined, string][] = [
      [undefined, "unauthorized"],
      ["Basic x", "unauthorized"],
      [`Bearer ${await token({ sub: "u", role: "admin" }, "HS256", "x".repeat(40))}`, "unauthorized"],
      [`Bearer ${await token({ sub: "u", role: "admin" }, "HS512")}`, "unauthorized"],
      [`Bearer ${await token({ sub: "u", role: "admin" }, "HS256", segredo, "")}`, "unauthorized"],
      [`Bearer ${await token({ sub: " ", role: "admin" })}`, "unauthorized"],
      [`Bearer ${await token({ role: "admin" })}`, "unauthorized"],
      [`Bearer ${await token({ sub: "u", role: "operador_estoque" })}`, "forbidden"],
      [`Bearer ${await token({ sub: "u" })}`, "forbidden"],
    ];
    for (const [auth, codigo] of casos) {
      const e = await autenticarUpload(pedido(auth)).catch((x: unknown) => x);
      expect(BlobError.is(e) && e.code).toBe(codigo);
    }
  });

  it("segredo curto é erro do servidor", async () => {
    vi.stubEnv("JWT_SECRET", "curto");
    const e = await autenticarUpload(pedido("Bearer x")).catch((x: unknown) => x);
    expect(BlobError.is(e) && e.status).toBe(500);
  });
});

describe("handler do Upstash", () => {
  beforeEach(() => reiniciarHandler());

  it("exige o token do bucket", () => {
    vi.stubEnv("UPSTASH_BLOB_TOKEN", "");
    expect(() => handlerUpload()).toThrow("UPSTASH_BLOB_TOKEN");
  });

  it("2 MiB, JPEG/PNG, chave captures/<uuid>/<nome> e URL pública", () => {
    // Arrange
    vi.stubEnv("UPSTASH_BLOB_TOKEN", "tok");
    // Act
    const h = handlerUpload();
    // Assert
    expect(handlerUpload()).toBe(h);
    const o = capturado.opcoes as {
      constraints: { maxSize: number; contentTypes: string[] };
      onBeforeUpload: (a: { file: { name: string } }) => { path: string };
      onUploadComplete: (a: { path: string; url?: string }) => unknown;
      onError: (a: { error: unknown }) => void;
    };
    expect(o.constraints).toEqual({ maxSize: MAX_BYTES, contentTypes: ["image/jpeg", "image/png"] });
    expect(o.onBeforeUpload({ file: { name: "foto-1.jpg" } }).path).toMatch(/^captures\/[0-9a-f-]{36}\/foto-1\.jpg$/);
    expect(() => o.onBeforeUpload({ file: { name: "../x.jpg" } })).toThrow();
    expect(o.onUploadComplete({ path: "captures/a/qrcode.png", url: "https://b.blob.upstash.io/captures/a/qrcode.png" })).toEqual({
      publicUrl: "https://b.blob.upstash.io/captures/a/qrcode.png",
      key: "captures/a/qrcode.png",
    });
    expect(() => o.onUploadComplete({ path: "x" })).toThrow("público");
    const log = vi.spyOn(console, "error").mockImplementation(() => undefined);
    o.onError({ error: new BlobError("forbidden") });
    expect(log).not.toHaveBeenCalled();
    o.onError({ error: new Error("bucket fora") });
    expect(log).toHaveBeenCalled();
    expect(PADRAO_NOME.test("qrcode.png")).toBe(true);
    expect(PADRAO_NOME.test("a.gif")).toBe(false);
  });

  it("rota delega ao handler e responde 503 quando ele não existe", async () => {
    // Arrange
    vi.stubEnv("UPSTASH_BLOB_TOKEN", "tok");
    capturado.handler.GET.mockResolvedValue(new Response("g"));
    capturado.handler.POST.mockResolvedValue(new Response("p"));
    // Act + Assert
    expect(await (await rota.GET(pedido())).text()).toBe("g");
    expect(await (await rota.POST(pedido())).text()).toBe("p");
    reiniciarHandler();
    vi.stubEnv("UPSTASH_BLOB_TOKEN", "");
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    expect((await rota.GET(pedido())).status).toBe(503);
    expect((await rota.POST(pedido())).status).toBe(503);
  });
});
