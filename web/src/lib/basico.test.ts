import { describe, expect, it, vi } from "vitest";

import { jwt } from "@/test/util";

import { apagarToken, lerTokenValido, motivoTokenInvalido, normalizarToken, papeisDoToken, salvarToken, temPapel, tokenValido } from "./authToken";
import { apiUrl, provedorUpload, qrUrl } from "./config";
import { ErroSync, buscar, classificar, erroDaResposta } from "./http";

describe("authToken", () => {
  it("aceita token com exp no futuro e lê os papéis", () => {
    // Arrange
    const t = jwt({ role: ["tecnico", "admin", "root", 3] });
    // Act + Assert
    expect(tokenValido(t)).toBe(true);
    expect(papeisDoToken(t)).toEqual(["tecnico", "admin"]);
    expect(temPapel(t, "admin")).toBe(true);
    expect(temPapel(t, "operador")).toBe(false);
  });

  it("recusa token vencido, sem exp ou malformado", () => {
    expect(tokenValido(jwt({ exp: Math.floor(Date.now() / 1000) - 1 }))).toBe(false);
    expect(tokenValido(jwt({ exp: "amanhã" }))).toBe(false);
    expect(tokenValido("a.b")).toBe(false);
    expect(tokenValido("a..c")).toBe(false);
    expect(tokenValido("a.%%%.c")).toBe(false);
    expect(tokenValido(`a.${btoa("123")}.c`)).toBe(false);
    expect(papeisDoToken("lixo")).toEqual([]);
  });

  it("explica por que o texto colado não serve", () => {
    expect(motivoTokenInvalido("")).toContain("Cole");
    expect(motivoTokenInvalido("x".repeat(64))).toContain("JWT_SECRET");
    expect(motivoTokenInvalido("a.b")).toContain("3 partes");
    expect(motivoTokenInvalido("a.%%%.c")).toContain("corrompido");
    expect(motivoTokenInvalido(jwt({ exp: "amanhã" }))).toContain("validade");
    expect(motivoTokenInvalido(jwt({ exp: Math.floor(Date.now() / 1000) - 60 }))).toContain("venceu em");
    expect(motivoTokenInvalido(jwt({ role: "root" }))).toContain("papel");
    expect(motivoTokenInvalido(jwt())).toBeNull();
  });

  it("limpa Bearer, aspas e quebras de linha do token colado", () => {
    const t = jwt();
    expect(normalizarToken(`  Bearer ${t.slice(0, 20)}\n${t.slice(20)}  `)).toBe(t);
    expect(normalizarToken(`"${t}"`)).toBe(t);
  });

  it("guarda, lê e apaga; token vencido guardado é removido", () => {
    // Arrange
    const bom = jwt();
    // Act
    salvarToken(` ${bom} `);
    // Assert
    expect(lerTokenValido()).toBe(bom);
    apagarToken();
    expect(lerTokenValido()).toBeNull();
    window.localStorage.setItem("aipcell_token", jwt({ exp: 1 }));
    expect(lerTokenValido()).toBeNull();
    expect(window.localStorage.getItem("aipcell_token")).toBeNull();
    expect(() => salvarToken("  ")).toThrow();
  });
});

describe("config", () => {
  it("monta URLs com e sem base e escolhe o provedor de upload", () => {
    // Arrange + Act + Assert
    expect(apiUrl("/api/v1/capturas")).toBe("/api/v1/capturas");
    vi.stubEnv("NEXT_PUBLIC_API_BASE_URL", "https://api.loja.test//");
    vi.stubEnv("NEXT_PUBLIC_QR_BASE_URL", "https://qr.loja.test/");
    expect(apiUrl("/x")).toBe("https://api.loja.test/x");
    expect(qrUrl("/qr/generate")).toBe("https://qr.loja.test/qr/generate");
    expect(provedorUpload()).toBe("presign");
    vi.stubEnv("NODE_ENV", "production");
    expect(provedorUpload()).toBe("upstash");
    vi.stubEnv("NEXT_PUBLIC_UPLOAD_PROVIDER", "presign");
    expect(provedorUpload()).toBe("presign");
    vi.stubEnv("NEXT_PUBLIC_UPLOAD_PROVIDER", "upstash");
    vi.stubEnv("NODE_ENV", "test");
    expect(provedorUpload()).toBe("upstash");
  });
});

describe("http", () => {
  it.each([
    [401, "captura", "autenticacao"],
    [0, "captura", "transitoria"],
    [408, "captura", "transitoria"],
    [429, "qr", "transitoria"],
    [503, "presign", "transitoria"],
    [400, "captura", "permanente"],
    [403, "captura", "permanente"],
    [415, "qr", "permanente"],
    [403, "upload", "transitoria"],
    [413, "upload", "permanente"],
  ] as const)("status %i na etapa %s é %s", (status, etapa, tipo) => {
    expect(classificar(status, etapa)).toBe(tipo);
  });

  it("lê problem+json com detail e erros de campo", async () => {
    // Arrange
    const r = new Response(JSON.stringify({ detail: "payload invalido", erros: [{ campo: "sku", codigo: "obrigatorio" }, { campo: 1 }] }), { status: 400 });
    // Act
    const e = await erroDaResposta(r, "captura");
    // Assert
    expect(e).toBeInstanceOf(ErroSync);
    expect(e.tipo).toBe("permanente");
    expect(e.message).toContain("payload invalido");
    expect(e.erros).toEqual([{ campo: "sku", codigo: "obrigatorio" }]);
  });

  it("usa o title, ou só o status quando não é JSON", async () => {
    expect((await erroDaResposta(new Response(JSON.stringify({ title: "Forbidden" }), { status: 403 }), "qr")).message).toContain("Forbidden");
    const semCorpo = await erroDaResposta(new Response("oops", { status: 502 }), "upload");
    expect(semCorpo.message).toBe("Falha ao enviar a foto (HTTP 502)");
    expect(semCorpo.erros).toEqual([]);
  });

  it("falha de rede vira erro transitório com status 0", async () => {
    // Arrange
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    // Act
    const e = await buscar("/x", {}, "captura").catch((x: unknown) => x);
    // Assert
    expect(e).toMatchObject({ status: 0, tipo: "transitoria", etapa: "captura" });
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue("texto"));
    expect(await buscar("/x", {}, "qr").catch((x: unknown) => (x as Error).message)).toContain("texto");
  });

  it("buscar aborta pedido sem resposta (a fila não trava)", async () => {
    // Arrange
    let sinal: AbortSignal | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn((_: string, init: RequestInit) => {
        sinal = init.signal ?? undefined;
        return new Promise<Response>(() => undefined);
      }),
    );
    // Act
    const e = await buscar("/x", {}, "qr", 20).catch((x: unknown) => x);
    // Assert
    expect(e).toMatchObject({ status: 0, tipo: "transitoria", etapa: "qr" });
    expect((e as Error).message).toContain("Tempo esgotado");
    expect(sinal?.aborted).toBe(true);
  });
});
