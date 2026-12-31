import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { json, jpeg, png, rotear } from "@/test/util";

import { ErroSync } from "../http";
import { rascunhoVazio, type Rascunho } from "../rascunho";
import type { Uploader } from "../upload";
import { MAX_ETIQUETAS, atualizarItem, contarFila, listarEtiquetas, listarFila, obterItem, removerItem, salvarEtiqueta, salvarNovo } from "./db";
import {
  EVENTO_AUTENTICACAO,
  EVENTO_ETIQUETAS_REMOVIDAS,
  EVENTO_FILA,
  EVENTO_SINCRONIZADA,
  MAX_TENTATIVAS,
  NOME_TRAVA,
  atrasoComJitter,
  descartar,
  enfileirarCaptura,
  enviarItem,
  limparEtiquetasLocais,
  proximoVencimento,
  reconciliarEtiquetas,
  registrarFalha,
  registrarSyncOnline,
  retomarAutenticacao,
  sincronizarFila,
  tentarDeNovo,
  type OpcoesSync,
} from "./sync";

const rascunho = (): Rascunho => ({
  ...rascunhoVazio("fones"),
  sku: "FON-001",
  nome: "Fone TWS Pro",
  locacao: "Prateleira A2 (Fones)",
  precoCentavos: 3990,
});

function uploaderFalso(falhas: Record<string, ErroSync> = {}) {
  const enviados: string[] = [];
  const up: Uploader = vi.fn(async (_b: Blob, nome: string) => {
    if (falhas[nome]) throw falhas[nome];
    enviados.push(nome);
    return `https://loja.blob.upstash.io/captures/${enviados.length}/${nome}`;
  });
  return { up, enviados };
}

const qrFalso = () => vi.fn(async () => png());
const erro = (status: number, etapa: ErroSync["etapa"] = "captura", tipo: ErroSync["tipo"] = "transitoria") => new ErroSync(`HTTP ${status}`, status, etapa, tipo);

function opcoes(alt: Partial<OpcoesSync> = {}): OpcoesSync & { up: Uploader; enviados: string[]; gerarQR: ReturnType<typeof qrFalso> } {
  const { up, enviados } = uploaderFalso();
  return { token: "tok", uploader: up, gerarQR: qrFalso(), aleatorio: () => 1, ...alt, up, enviados } as never;
}

describe("db", () => {
  it("guarda antes de enviar, com fotos em bytes, e lê de volta como Blob", async () => {
    // Arrange + Act
    const item = await salvarNovo(rascunho(), [jpeg(8), png(4)]);
    const lido = await obterItem(item.id);
    // Assert
    expect(lido?.status).toBe("PENDING");
    expect(lido?.requestId).toMatch(/^[0-9a-f-]{36}$/);
    expect(lido?.fotos.map((f) => [f.type, f.size])).toEqual([
      ["image/jpeg", 16],
      ["image/png", 14],
    ]);
    expect(new Uint8Array(await lido!.fotos[0]!.arrayBuffer())[0]).toBe(0xff);
    expect(await contarFila()).toBe(1);
  });

  it("atualiza em uma transação, remove chaves undefined e falha se o item sumiu", async () => {
    // Arrange
    const item = await salvarNovo(rascunho(), [jpeg()]);
    await atualizarItem(item.id, { ultimoErro: "x", qrPng: png() });
    // Act
    await atualizarItem(item.id, { ultimoErro: undefined, tentativas: 3 });
    // Assert
    const lido = await obterItem(item.id);
    expect(lido).not.toHaveProperty("ultimoErro");
    expect(lido?.tentativas).toBe(3);
    expect(lido?.qrPng?.type).toBe("image/png");
    await expect(atualizarItem("nao-existe", { tentativas: 1 })).rejects.toThrow("sumiu");
  });

  it("lista na ordem de criação; remove", async () => {
    const a = await salvarNovo(rascunho(), [jpeg()]);
    const b = await salvarNovo(rascunho(), [jpeg()]);
    expect((await listarFila()).map((i) => i.id)).toEqual([a.id, b.id]);
    await removerItem(a.id);
    expect((await listarFila()).map((i) => i.id)).toEqual([b.id]);
  });

  it("etiquetas: mais recente primeiro, no máximo 30", async () => {
    // Arrange + Act
    for (let i = 0; i < MAX_ETIQUETAS + 2; i++) {
      await salvarEtiqueta({ requestId: `r${i}`, criadoEm: i, categoria: "fones", sku: "S", nome: "N", png: png(), qrCodeUrl: "q", fotoUrl: "f" });
    }
    // Assert
    const lista = await listarEtiquetas();
    expect(lista).toHaveLength(MAX_ETIQUETAS);
    expect(lista[0]!.requestId).toBe(`r${MAX_ETIQUETAS + 1}`);
    expect(lista[0]!.png.type).toBe("image/png");
  });

  const etiqueta = (requestId: string, criadoEm: number) => ({ requestId, criadoEm, categoria: "fones", sku: "S", nome: "N", png: png(), qrCodeUrl: "q", fotoUrl: "f" });

  it("reconciliar: etiqueta cuja captura sumiu do servidor sai do aparelho", async () => {
    // Arrange
    await salvarEtiqueta(etiqueta("11111111-1111-4111-8111-111111111111", 1));
    await salvarEtiqueta(etiqueta("22222222-2222-4222-8222-222222222222", 2));
    const chamadas = rotear({ "GET /api/v1/capturas/existentes": () => json({ existentes: ["11111111-1111-4111-8111-111111111111"] }) });
    const removidas: string[][] = [];
    const ouvirRemocao = (e: Event) => removidas.push((e as CustomEvent<string[]>).detail);
    window.addEventListener(EVENTO_ETIQUETAS_REMOVIDAS, ouvirRemocao);
    // Act
    const n = await reconciliarEtiquetas("tok");
    window.removeEventListener(EVENTO_ETIQUETAS_REMOVIDAS, ouvirRemocao);
    // Assert
    expect(n).toBe(1);
    expect((await listarEtiquetas()).map((e) => e.requestId)).toEqual(["11111111-1111-4111-8111-111111111111"]);
    expect(removidas).toEqual([["22222222-2222-4222-8222-222222222222"]]);
    expect(chamadas[0]!.url).toContain("ids=");
  });

  it("reconciliar: sem resposta clara (offline, API antiga, 5xx) não apaga nada", async () => {
    // Arrange
    await salvarEtiqueta(etiqueta("33333333-3333-4333-8333-333333333333", 1));
    for (const resposta of [() => json({}, 404), () => json({}, 500), () => json({ outra: 1 })]) {
      rotear({ "GET /api/v1/capturas/existentes": resposta });
      // Act + Assert
      expect(await reconciliarEtiquetas("tok")).toBe(0);
    }
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    expect(await reconciliarEtiquetas("tok")).toBe(0);
    expect(await listarEtiquetas()).toHaveLength(1);
  });

  it("sair limpa as etiquetas, mas não a fila", async () => {
    // Arrange
    await salvarEtiqueta(etiqueta("44444444-4444-4444-8444-444444444444", 1));
    await salvarNovo(rascunho(), [jpeg()]);
    // Act
    await limparEtiquetasLocais();
    // Assert
    expect(await listarEtiquetas()).toEqual([]);
    expect(await contarFila()).toBe(1);
  });
});

describe("enviarItem", () => {
  it("envia fotos, gera o QR da 1ª foto, sobe o QR e posta a captura com idempotência", async () => {
    // Arrange
    const chamadas = rotear({ "POST /api/v1/capturas": () => json({ id: "c1" }, 201) });
    const item = await salvarNovo(rascunho(), [jpeg(), png()]);
    const op = opcoes();
    // Act
    const etiqueta = await enviarItem(item, op);
    // Assert
    expect(op.enviados).toEqual(["foto-1.jpg", "foto-2.png", "qrcode.png"]);
    expect(op.gerarQR).toHaveBeenCalledWith(expect.objectContaining({ sku: "FON-001", categoria: "fones", precoCentavos: 3990, alvo: "https://loja.blob.upstash.io/captures/1/foto-1.jpg" }), "tok");
    const corpo = JSON.parse(chamadas[0]!.init.body as string) as Record<string, unknown>;
    expect(corpo).toMatchObject({
      request_id: item.requestId,
      fotos: ["https://loja.blob.upstash.io/captures/1/foto-1.jpg", "https://loja.blob.upstash.io/captures/2/foto-2.png"],
      qr_code_url: "https://loja.blob.upstash.io/captures/3/qrcode.png",
      target_url: "https://loja.blob.upstash.io/captures/1/foto-1.jpg",
    });
    expect((chamadas[0]!.init.headers as Record<string, string>)["X-Idempotency-Key"]).toBe(item.requestId);
    expect((chamadas[0]!.init.headers as Record<string, string>)["X-Captured-At"]).toBe(new Date(item.criadoEm).toISOString());
    expect(etiqueta).toMatchObject({ requestId: item.requestId, qrCodeUrl: "https://loja.blob.upstash.io/captures/3/qrcode.png", sku: "FON-001" });
  });

  it("retry não refaz o que já subiu: usa as URLs e o PNG guardados", async () => {
    // Arrange
    rotear({ "POST /api/v1/capturas": () => json({ detail: "fora" }, 503) });
    const item = await salvarNovo(rascunho(), [jpeg(), jpeg()]);
    const op = opcoes();
    await expect(enviarItem(item, op)).rejects.toMatchObject({ status: 503 });
    const salvo = (await obterItem(item.id))!;
    expect(salvo.fotosEnviadas).toHaveLength(2);
    expect(salvo.qrCodeUrl).toContain("qrcode.png");
    rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    const op2 = opcoes();
    // Act
    await enviarItem(salvo, op2);
    // Assert
    expect(op2.enviados).toEqual([]);
    expect(op2.gerarQR).not.toHaveBeenCalled();
  });

  it("QR gerado mas upload do QR falhou: no retry só sobe o PNG guardado", async () => {
    // Arrange
    const item = await salvarNovo(rascunho(), [jpeg()]);
    const falha = uploaderFalso({ "qrcode.png": erro(500, "upload") });
    await expect(enviarItem(item, opcoes({ uploader: falha.up }))).rejects.toMatchObject({ status: 500 });
    const salvo = (await obterItem(item.id))!;
    expect(salvo.qrPng?.type).toBe("image/png");
    rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    const op = opcoes();
    // Act
    await enviarItem(salvo, op);
    // Assert
    expect(op.gerarQR).not.toHaveBeenCalled();
    expect(op.enviados).toEqual(["qrcode.png"]);
  });

  it("409 é sucesso idempotente; 400 traz os erros de campo", async () => {
    const item = await salvarNovo(rascunho(), [jpeg()]);
    rotear({ "POST /api/v1/capturas": () => json({ type: "duplicada" }, 409) });
    await expect(enviarItem(item, opcoes())).resolves.toMatchObject({ requestId: item.requestId });
    rotear({ "POST /api/v1/capturas": () => json({ erros: [{ campo: "sku", codigo: "invalido" }] }, 400) });
    await expect(enviarItem((await obterItem(item.id))!, opcoes())).rejects.toMatchObject({ tipo: "permanente", erros: [{ campo: "sku", codigo: "invalido" }] });
  });
});

describe("registrarFalha", () => {
  it("401 -> AUTH_REQUIRED sem gastar tentativa; 4xx -> REJECTED; rede -> PENDING com backoff", async () => {
    // Arrange
    const a = await salvarNovo(rascunho(), [jpeg()]);
    // Act + Assert
    expect(await registrarFalha(a.id, erro(401, "captura", "autenticacao"))).toBe("AUTH_REQUIRED");
    expect((await obterItem(a.id))?.tentativas).toBe(0);
    expect(await registrarFalha(a.id, new ErroSync("x", 400, "captura", "permanente", [{ campo: "sku", codigo: "x" }]))).toBe("REJECTED");
    expect((await obterItem(a.id))?.errosCampos).toEqual([{ campo: "sku", codigo: "x" }]);
    expect(await registrarFalha(a.id, new TypeError("Failed to fetch"), { agora: () => 1000, aleatorio: () => 0 })).toBe("PENDING");
    const lido = (await obterItem(a.id))!;
    expect(lido.tentativas).toBe(1);
    expect(lido.proximaTentativaEm).toBe(1000 + 500);
    expect(lido.ultimoErro).toBe("Failed to fetch");
    expect(lido).not.toHaveProperty("errosCampos");
    await registrarFalha(a.id, "texto");
    expect((await obterItem(a.id))?.ultimoErro).toBe("texto");
    await expect(registrarFalha("sumiu", erro(500))).rejects.toThrow("sumiu");
  });

  it(`esgota na ${MAX_TENTATIVAS}ª falha transitória`, async () => {
    const a = await salvarNovo(rascunho(), [jpeg()]);
    for (let i = 1; i < MAX_TENTATIVAS; i++) expect(await registrarFalha(a.id, erro(503))).toBe("PENDING");
    expect(await registrarFalha(a.id, erro(503))).toBe("RETRY_EXHAUSTED");
    expect((await obterItem(a.id))?.proximaTentativaEm).toBe(0);
  });

  it("backoff exponencial com jitter e teto de 5 min", () => {
    expect(atrasoComJitter(1, () => 1)).toBe(1000);
    expect(atrasoComJitter(1, () => 0)).toBe(500);
    expect(atrasoComJitter(4, () => 1)).toBe(8000);
    expect(atrasoComJitter(20, () => 1)).toBe(300_000);
    expect(atrasoComJitter(0, () => 1)).toBe(1000);
    const x = atrasoComJitter(3);
    expect(x).toBeGreaterThanOrEqual(2000);
    expect(x).toBeLessThanOrEqual(4000);
  });
});

describe("sincronizarFila", () => {
  let eventos: string[];
  const ouvir = (e: Event) => eventos.push(e.type);
  beforeEach(() => {
    eventos = [];
    for (const n of [EVENTO_FILA, EVENTO_SINCRONIZADA, EVENTO_AUTENTICACAO]) window.addEventListener(n, ouvir);
  });
  afterEach(() => {
    for (const n of [EVENTO_FILA, EVENTO_SINCRONIZADA, EVENTO_AUTENTICACAO]) window.removeEventListener(n, ouvir);
  });

  it("envia o que venceu, remove da fila, guarda a etiqueta e avisa", async () => {
    // Arrange
    rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    await salvarNovo(rascunho(), [jpeg()]);
    const futuro = await salvarNovo(rascunho(), [jpeg()]);
    await atualizarItem(futuro.id, { proximaTentativaEm: Date.now() + 60_000 });
    const rejeitado = await salvarNovo(rascunho(), [jpeg()]);
    await atualizarItem(rejeitado.id, { status: "REJECTED" });
    // Act
    const r = await sincronizarFila(opcoes());
    // Assert
    expect(r).toMatchObject({ enviadas: 1, falhas: 0, pulado: false });
    expect((await listarFila()).map((i) => i.id)).toEqual([futuro.id, rejeitado.id]);
    expect(await listarEtiquetas()).toHaveLength(1);
    expect(eventos).toContain(EVENTO_SINCRONIZADA);
  });

  it("sincronizar agora (forcar) envia o que ainda estava no backoff", async () => {
    // Arrange
    rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    const futuro = await salvarNovo(rascunho(), [jpeg()]);
    await atualizarItem(futuro.id, { proximaTentativaEm: Date.now() + 60_000, tentativas: 3 });
    // Act
    const r = await sincronizarFila(opcoes({ forcar: true }));
    // Assert
    expect(r.enviadas).toBe(1);
    expect(await listarFila()).toEqual([]);
  });

  it("o QR não espera as outras fotos: gera logo depois da 1ª", async () => {
    // Arrange
    rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    const item = await salvarNovo(rascunho(), [jpeg(), jpeg()]);
    let liberarFoto2!: () => void;
    const foto2 = new Promise<void>((ok) => (liberarFoto2 = ok));
    const gerarQR = qrFalso();
    const up: Uploader = vi.fn(async (_b: Blob, nome: string) => {
      if (nome === "foto-2.jpg") await foto2;
      return `https://loja.blob.upstash.io/captures/x/${nome}`;
    });
    // Act
    const envio = enviarItem(item, opcoes({ uploader: up, gerarQR }));
    await vi.waitFor(() => expect(gerarQR).toHaveBeenCalled());
    liberarFoto2();
    const etiqueta = await envio;
    // Assert
    expect(etiqueta.qrCodeUrl).toContain("qrcode.png");
    expect((await obterItem(item.id))?.fotosEnviadas).toHaveLength(2);
  });

  it("401 pausa a passada: o primeiro vira AUTH_REQUIRED e os outros nem são tentados", async () => {
    // Arrange
    const chamadas = rotear({ "POST /api/v1/capturas": () => json({}, 401) });
    const a = await salvarNovo(rascunho(), [jpeg()]);
    const b = await salvarNovo(rascunho(), [jpeg()]);
    // Act
    const r = await sincronizarFila(opcoes());
    // Assert
    expect(r).toMatchObject({ falhas: 1, autenticacao: 1 });
    expect(chamadas).toHaveLength(1);
    expect((await obterItem(a.id))?.status).toBe("AUTH_REQUIRED");
    expect((await obterItem(b.id))?.status).toBe("PENDING");
    expect(eventos).toContain(EVENTO_AUTENTICACAO);
    // after a new login
    expect(await retomarAutenticacao()).toBe(1);
    expect((await obterItem(a.id))?.status).toBe("PENDING");
    expect(await retomarAutenticacao()).toBe(0);
  });

  it("conta rejeitadas e esgotadas", async () => {
    // Arrange
    rotear({ "POST /api/v1/capturas": () => json({}, 422) });
    const a = await salvarNovo(rascunho(), [jpeg()]);
    const b = await salvarNovo(rascunho(), [jpeg()]);
    await atualizarItem(b.id, { tentativas: MAX_TENTATIVAS - 1 });
    // Act
    const r1 = await sincronizarFila(opcoes());
    await atualizarItem(b.id, { status: "PENDING", proximaTentativaEm: 0, tentativas: MAX_TENTATIVAS - 1 });
    rotear({ "POST /api/v1/capturas": () => json({}, 503) });
    const r2 = await sincronizarFila(opcoes());
    // Assert
    expect(r1.rejeitadas).toBe(2);
    expect(r2.esgotadas).toBe(1);
    expect((await obterItem(a.id))?.status).toBe("REJECTED");
    expect((await obterItem(b.id))?.status).toBe("RETRY_EXHAUSTED");
  });

  it("single-flight: chamadas simultâneas na mesma aba compartilham a passada", async () => {
    // Arrange
    let liberar!: () => void;
    const portao = new Promise<void>((ok) => (liberar = ok));
    rotear({ "POST /api/v1/capturas": async () => (await portao, json({}, 201)) });
    await salvarNovo(rascunho(), [jpeg()]);
    const op = opcoes();
    // Act
    const p1 = sincronizarFila(op);
    const p2 = sincronizarFila(op);
    liberar();
    // Assert
    expect(p1).toBe(p2);
    expect((await p1).enviadas).toBe(1);
    expect(op.enviados).toHaveLength(2); // foto + qr, uma vez só
  });

  it("Web Locks: outra aba com a trava faz esta pular", async () => {
    // Arrange
    const request = vi.fn(async (nome: string, op: { ifAvailable: boolean }, cb: (t: unknown) => Promise<unknown>) => {
      expect(nome).toBe(NOME_TRAVA);
      expect(op.ifAvailable).toBe(true);
      return cb(null);
    });
    Object.defineProperty(navigator, "locks", { configurable: true, value: { request } });
    await salvarNovo(rascunho(), [jpeg()]);
    // Act
    const r = await sincronizarFila(opcoes());
    // Assert
    expect(r.pulado).toBe(true);
    expect(await contarFila()).toBe(1);
    // with the lock granted it runs
    rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    request.mockImplementation(async (_n, _o, cb) => cb({ name: NOME_TRAVA }));
    expect((await sincronizarFila(opcoes())).enviadas).toBe(1);
    Reflect.deleteProperty(navigator, "locks");
  });

  it("offline não tenta nada", async () => {
    Object.defineProperty(navigator, "onLine", { configurable: true, value: false });
    await salvarNovo(rascunho(), [jpeg()]);
    expect(await sincronizarFila(opcoes())).toMatchObject({ pulado: true, enviadas: 0 });
  });
});

describe("ações da fila", () => {
  it("enfileirar avisa; tentar de novo zera; descartar remove; próximo vencimento", async () => {
    // Arrange
    const eventos: string[] = [];
    const ouvir = (e: Event) => eventos.push(e.type);
    window.addEventListener(EVENTO_FILA, ouvir);
    window.addEventListener("fila-nova", ouvir);
    // Act
    const a = await enfileirarCaptura(rascunho(), [jpeg()]);
    await atualizarItem(a.id, { status: "REJECTED", tentativas: 3, ultimoErro: "x", proximaTentativaEm: 0 });
    expect(await proximoVencimento()).toBeUndefined();
    await tentarDeNovo(a.id);
    // Assert
    expect(await obterItem(a.id)).toMatchObject({ status: "PENDING", tentativas: 0 });
    expect(await obterItem(a.id)).not.toHaveProperty("ultimoErro");
    expect(await proximoVencimento()).toBe(0);
    await descartar(a.id);
    expect(await contarFila()).toBe(0);
    expect(eventos).toEqual(expect.arrayContaining([EVENTO_FILA, "fila-nova"]));
    window.removeEventListener(EVENTO_FILA, ouvir);
    window.removeEventListener("fila-nova", ouvir);
  });
});

describe("registrarSyncOnline", () => {
  afterEach(() => vi.useRealTimers());

  it("ao entrar retoma AUTH_REQUIRED e sincroniza; acorda com online, nova captura e aba visível", async () => {
    // Arrange
    const chamadas = rotear({ "POST /api/v1/capturas": () => json({}, 201) });
    const preso = await salvarNovo(rascunho(), [jpeg()]);
    await atualizarItem(preso.id, { status: "AUTH_REQUIRED" });
    // Act
    const parar = registrarSyncOnline(opcoes());
    await vi.waitFor(async () => expect(await contarFila()).toBe(0));
    await enfileirarCaptura(rascunho(), [jpeg()]);
    await vi.waitFor(async () => expect(await contarFila()).toBe(0));
    await salvarNovo(rascunho(), [jpeg()]);
    window.dispatchEvent(new Event("online"));
    await vi.waitFor(async () => expect(await contarFila()).toBe(0));
    await salvarNovo(rascunho(), [jpeg()]);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.waitFor(async () => expect(await contarFila()).toBe(0));
    parar();
    // Assert
    expect(chamadas.filter((c) => c.url.endsWith("/capturas"))).toHaveLength(4);
    await salvarNovo(rascunho(), [jpeg()]);
    window.dispatchEvent(new Event("online"));
    await new Promise((ok) => setTimeout(ok, 50));
    expect(await contarFila()).toBe(1);
  });

  it("agenda a próxima tentativa pelo backoff", async () => {
    // Arrange
    let n = 0;
    rotear({ "POST /api/v1/capturas": () => (++n === 1 ? json({}, 503) : json({}, 201)) });
    await salvarNovo(rascunho(), [jpeg()]);
    // Act
    const parar = registrarSyncOnline(opcoes({ aleatorio: () => 0 }));
    // Assert: 1st try fails (backoff 500 ms), the timer retries by itself
    await vi.waitFor(async () => expect(await contarFila()).toBe(0), { timeout: 4000 });
    expect(n).toBe(2);
    parar();
  });
});
