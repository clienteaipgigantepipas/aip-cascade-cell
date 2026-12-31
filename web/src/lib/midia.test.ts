import { beforeEach, describe, expect, it, vi } from "vitest";

import { BYTES_PNG, jpeg, json, png, respostaPng, rotear } from "@/test/util";

import { codificadorNavegador, ehJpeg, ehPng, FotoInvalida, MAX_BYTES, novasDimensoes, prepararFoto, type Codificador } from "./imagem";
import { gerarEtiqueta } from "./qr";
import { uploadPresign, uploadUpstash, uploaderPadrao, urlPublicaValida } from "./upload";

const enviarUpstash = vi.hoisted(() => vi.fn());
vi.mock("@upstash/blob/browser", async () => {
  class BlobError extends Error {
    constructor(readonly status: number) {
      super(`blob ${status}`);
    }
    static is(e: unknown): e is BlobError {
      return e instanceof BlobError;
    }
  }
  return { BlobError, upload: enviarUpstash };
});

function codificador(d = { largura: 800, altura: 600 }, tamanhos: number[] = [1000]): Codificador & { reduzir: ReturnType<typeof vi.fn> } {
  let n = 0;
  return {
    medir: vi.fn(async () => d),
    reduzir: vi.fn(async () => new Blob([new Uint8Array(tamanhos[Math.min(n++, tamanhos.length - 1)]!)], { type: "image/jpeg" })),
  };
}

describe("imagem", () => {
  it("reconhece JPEG e PNG pelos bytes, não pelo tipo declarado", async () => {
    expect(await ehJpeg(jpeg(4, "image/png"))).toBe(true);
    expect(await ehPng(png(4, "text/plain"))).toBe(true);
    expect(await ehJpeg(png())).toBe(false);
    expect(await ehPng(new Blob(["<html>"]))).toBe(false);
    expect(await ehJpeg(new Blob([]))).toBe(false);
  });

  it("recusa o que não é JPEG/PNG", async () => {
    await expect(prepararFoto(new Blob(["GIF89a"], { type: "image/gif" }), codificador())).rejects.toBeInstanceOf(FotoInvalida);
  });

  it("foto pequena passa sem reprocessar e corrige o tipo declarado", async () => {
    // Arrange
    const c = codificador();
    const f = jpeg(10, "");
    // Act
    const r = await prepararFoto(f, c);
    // Assert
    expect(c.reduzir).not.toHaveBeenCalled();
    expect(r.type).toBe("image/jpeg");
    const p = png(4);
    expect(await prepararFoto(p, c)).toBe(p);
  });

  it("foto grande é reduzida a 2048 px no maior lado mantendo a proporção", async () => {
    // Arrange
    const c = codificador({ largura: 4000, altura: 3000 });
    // Act
    const r = await prepararFoto(jpeg(), c);
    // Assert
    expect(c.reduzir).toHaveBeenCalledWith(expect.any(Blob), { largura: 2048, altura: 1536 }, 0.85);
    expect(r.type).toBe("image/jpeg");
  });

  it("baixa a qualidade até caber em 2 MB, ou desiste", async () => {
    // Arrange
    const c = codificador({ largura: 1000, altura: 1000 }, [MAX_BYTES + 1, 500]);
    const arquivo = new Blob([new Uint8Array([0xff, 0xd8, 0xff]), new Uint8Array(MAX_BYTES)], { type: "image/jpeg" });
    // Act
    const r = await prepararFoto(arquivo, c);
    // Assert
    expect(c.reduzir).toHaveBeenCalledTimes(2);
    expect(r.size).toBe(500);
    await expect(prepararFoto(arquivo, codificador({ largura: 1000, altura: 1000 }, [MAX_BYTES + 1]))).rejects.toThrow("2 MB");
  });

  it("foto ilegível vira FotoInvalida", async () => {
    const c: Codificador = { medir: vi.fn().mockRejectedValue(new Error("decode")), reduzir: vi.fn() };
    await expect(prepararFoto(jpeg(), c)).rejects.toThrow("corrompida");
  });

  it("novasDimensoes", () => {
    expect(novasDimensoes({ largura: 100, altura: 50 })).toEqual({ largura: 100, altura: 50 });
    expect(novasDimensoes({ largura: 1000, altura: 4000 }, 2000)).toEqual({ largura: 500, altura: 2000 });
    expect(novasDimensoes({ largura: 1, altura: 10000 }, 100)).toEqual({ largura: 1, altura: 100 });
  });
});

describe("codificadorNavegador", () => {
  it("cai para createImageBitmap sem opções quando o navegador recusa imageOrientation", async () => {
    // Arrange
    const close = vi.fn();
    const cib = vi.fn().mockRejectedValueOnce(new TypeError("opção não suportada")).mockResolvedValue({ width: 4000, height: 3000, close });
    vi.stubGlobal("createImageBitmap", cib);
    // Act
    const d = await codificadorNavegador.medir(jpeg());
    // Assert
    expect(d).toEqual({ largura: 4000, altura: 3000 });
    expect(cib).toHaveBeenCalledTimes(2);
    expect(cib.mock.calls[1]).toHaveLength(1);
    expect(close).toHaveBeenCalled();
    vi.unstubAllGlobals();
  });
});

describe("qr", () => {
  it("manda a 1ª foto como arquivo + metadados, modo label e ECC H", async () => {
    // Arrange
    const chamadas = rotear({ "POST /qr/generate": () => respostaPng() });
    // Act
    const r = await gerarEtiqueta(
      { foto: png(), sku: "FON-1", nome: "Fone", categoria: "fones", precoCentavos: 3990, locacao: "Prateleira A2 (Fones)", alvo: "https://x.test/captures/a/foto-1.png" },
      "tok",
    );
    // Assert
    expect(r.type).toBe("image/png");
    const corpo = chamadas[0]!.init.body as FormData;
    expect((corpo.get("imagem") as File).name).toBe("foto-1.png");
    expect(Object.fromEntries([...corpo.entries()].filter(([k]) => k !== "imagem"))).toEqual({
      sku: "FON-1",
      nome: "Fone",
      categoria: "fones",
      preco_centavos: "3990",
      locacao: "Prateleira A2 (Fones)",
      target_url: "https://x.test/captures/a/foto-1.png",
      mode: "label",
      ecc: "H",
    });
    expect((chamadas[0]!.init.headers as Record<string, string>).Authorization).toBe("Bearer tok");
  });

  it("modo qr_only, tipo corrigido; resposta que não é PNG ou com erro falha", async () => {
    // Arrange
    rotear({ "POST /qr/generate": () => new Response(new Uint8Array(BYTES_PNG), { status: 200 }) });
    const pedido = { foto: jpeg(), sku: "S", nome: "No", categoria: "fones", precoCentavos: 1, locacao: "L", alvo: "https://a.test/captures/b", modo: "qr_only" as const };
    // Act + Assert
    expect((await gerarEtiqueta(pedido, "t")).type).toBe("image/png");
    rotear({ "POST /qr/generate": () => new Response("<html>", { status: 200 }) });
    await expect(gerarEtiqueta(pedido, "t")).rejects.toMatchObject({ etapa: "qr", tipo: "transitoria" });
    rotear({ "POST /qr/generate": () => json({ detail: "invalid QR request", erros: [{ campo: "sku", codigo: "invalido" }] }, 400) });
    await expect(gerarEtiqueta(pedido, "t")).rejects.toMatchObject({ status: 400, tipo: "permanente" });
    rotear({ "POST /qr/generate": () => json({ detail: "token" }, 401) });
    await expect(gerarEtiqueta(pedido, "t")).rejects.toMatchObject({ tipo: "autenticacao" });
  });
});

describe("upload", () => {
  beforeEach(() => enviarUpstash.mockReset());

  it("urlPublicaValida segue a regra /captures/ do contrato", () => {
    expect(urlPublicaValida("https://loja.blob.upstash.io/captures/u/foto-1.jpg")).toBe(true);
    for (const ruim of ["http://x.test/captures/a.jpg", "https://x.test/outra/a.jpg", "https://x.test/captures/a.jpg?x=1", "https://x.test:8443/captures/a.jpg", "https://x.test/captures/../a.jpg", "nao url", 3]) {
      expect(urlPublicaValida(ruim)).toBe(false);
    }
  });

  it("presign: pede a URL, faz PUT com o tipo e devolve a URL pública", async () => {
    // Arrange
    const chamadas = rotear({
      "POST /api/v1/presign": () => json({ url: "http://127.0.0.1:8080/api/v1/local-uploads/captures/k/foto-1.jpg", publicUrl: "https://fotos.test/captures/k/foto-1.jpg", method: "PUT" }),
      "PUT http://127.0.0.1:8080/": () => new Response(null, { status: 201 }),
    });
    // Act
    const url = await uploadPresign(jpeg(), "foto-1.jpg", "tok");
    // Assert
    expect(url).toBe("https://fotos.test/captures/k/foto-1.jpg");
    expect(JSON.parse(chamadas[0]!.init.body as string)).toEqual({ filename: "foto-1.jpg", contentType: "image/jpeg", size: 24 });
    expect((chamadas[1]!.init.headers as Record<string, string>)["Content-Type"]).toBe("image/jpeg");
  });

  it("presign: erros de autorização, URL fora do padrão e PUT recusado", async () => {
    rotear({ "POST /api/v1/presign": () => json({ detail: "x" }, 401) });
    await expect(uploadPresign(jpeg(), "a.jpg", "t")).rejects.toMatchObject({ etapa: "presign", tipo: "autenticacao" });
    rotear({ "POST /api/v1/presign": () => json({ url: "http://x", publicUrl: "https://evil.test/a.jpg" }) });
    await expect(uploadPresign(jpeg(), "a.jpg", "t")).rejects.toMatchObject({ tipo: "permanente" });
    rotear({
      "POST /api/v1/presign": () => json({ url: "http://up/x", publicUrl: "https://f.test/captures/x/a.jpg" }),
      "PUT http://up/": () => new Response(null, { status: 413 }),
    });
    await expect(uploadPresign(new Blob([new Uint8Array([1])]), "a.jpg", "t")).rejects.toMatchObject({ etapa: "upload", tipo: "permanente" });
  });

  it("upstash: envia File com o nome e o Bearer, valida a URL devolvida", async () => {
    // Arrange
    enviarUpstash.mockReturnValue({ done: Promise.resolve({ data: { publicUrl: "https://b.blob.upstash.io/captures/u/qrcode.png" } }) });
    // Act
    const url = await uploadUpstash(png(), "qrcode.png", "tok");
    // Assert
    expect(url).toBe("https://b.blob.upstash.io/captures/u/qrcode.png");
    const [arquivo, opcoes] = enviarUpstash.mock.calls[0] as [File, { route: string; headers: () => Promise<Record<string, string>> }];
    expect(arquivo.name).toBe("qrcode.png");
    expect(opcoes.route).toBe("/api/upload");
    expect(await opcoes.headers()).toEqual({ authorization: "Bearer tok" });
  });

  it("upstash: BlobError vira erro HTTP, outro erro é transitório, URL ruim é permanente", async () => {
    const { BlobError } = (await import("@upstash/blob/browser")) as unknown as { BlobError: new (s: number) => Error };
    enviarUpstash.mockReturnValue({ done: Promise.reject(new BlobError(401)) });
    await expect(uploadUpstash(jpeg(), "a.jpg", "t")).rejects.toMatchObject({ status: 401, tipo: "autenticacao", message: "Falha ao enviar a foto (HTTP 401): blob 401" });
    enviarUpstash.mockReturnValue({ done: Promise.reject(new Error("rede")) });
    await expect(uploadUpstash(jpeg(), "a.jpg", "t")).rejects.toMatchObject({ status: 0, tipo: "transitoria" });
    enviarUpstash.mockReturnValue({ done: Promise.reject("x") });
    await expect(uploadUpstash(jpeg(), "a.jpg", "t")).rejects.toMatchObject({ tipo: "transitoria" });
    enviarUpstash.mockReturnValue({ done: Promise.resolve({ data: null }) });
    await expect(uploadUpstash(new Blob([]), "a.jpg", "t")).rejects.toMatchObject({ tipo: "permanente" });
  });

  it("uploaderPadrao segue o provedor", () => {
    vi.stubEnv("NEXT_PUBLIC_UPLOAD_PROVIDER", "upstash");
    expect(uploaderPadrao()).toBe(uploadUpstash);
    vi.stubEnv("NEXT_PUBLIC_UPLOAD_PROVIDER", "presign");
    expect(uploaderPadrao()).toBe(uploadPresign);
  });
});
