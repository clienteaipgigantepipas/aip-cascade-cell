// Queue sync, the AIP-CASCADE syncService made stricter:
// - persisted before any request; uploaded photo/QR URLs saved after each step;
// - single-flight in the tab and across tabs (Web Locks API);
// - 401 -> AUTH_REQUIRED and the pass stops until a new token;
// - 409 on POST /captura = already stored = success (never a retry loop);
// - validation 4xx -> REJECTED (never resent); network/408/429/5xx -> backoff
//   with jitter, RETRY_EXHAUSTED after 8 tries.
import { capturasExistentes } from "../api";
import { apiUrl } from "../config";
import { categoriaPorSlug } from "../contracts/catalogo";
import { ErroSync, buscar, cabecalhoAuth, erroDaResposta } from "../http";
import { gerarEtiqueta, type GeradorQR } from "../qr";
import { montarPayload, type Rascunho } from "../rascunho";
import { uploaderPadrao, type Uploader } from "../upload";
import {
  atualizarItem,
  listarEtiquetas,
  listarFila,
  obterItem,
  removerEtiquetas,
  removerItem,
  salvarEtiqueta,
  salvarNovo,
  type Etiqueta,
  type ItemFila,
  type StatusFila,
} from "./db";

export const MAX_TENTATIVAS = 8;
export const ATRASO_BASE_MS = 1000;
export const ATRASO_MAX_MS = 5 * 60 * 1000;
export const NOME_TRAVA = "aipcell-fila-sync";

export const EVENTO_FILA = "fila-alterada";
export const EVENTO_SINCRONIZADA = "captura-sincronizada";
export const EVENTO_AUTENTICACAO = "autenticacao-necessaria";
export const EVENTO_NOVA = "fila-nova";
/** detail: request_ids of the labels dropped from this device */
export const EVENTO_ETIQUETAS_REMOVIDAS = "etiquetas-removidas";

/** Ids being sent right now in this tab (the panel shows "Enviando…"). */
export const emEnvio = new Set<string>();

export interface OpcoesSync {
  token: string;
  uploader?: Uploader;
  gerarQR?: GeradorQR;
  agora?: () => number;
  aleatorio?: () => number;
  /** Manual "sync now": send PENDING items even if their backoff has not ended. */
  forcar?: boolean;
}

export interface ResultadoSync {
  enviadas: number;
  falhas: number;
  autenticacao: number;
  rejeitadas: number;
  esgotadas: number;
  /** another tab held the lock, or the device is offline */
  pulado: boolean;
}

const vazio = (pulado = false): ResultadoSync => ({ enviadas: 0, falhas: 0, autenticacao: 0, rejeitadas: 0, esgotadas: 0, pulado });

function emitir(nome: string, detalhe?: unknown): void {
  if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent(nome, { detail: detalhe }));
}

/** Delay before try n (1-based): min(5 min, 1 s * 2^(n-1)), times 0.5..1.0 (jitter). */
export function atrasoComJitter(tentativa: number, aleatorio: () => number = Math.random): number {
  const teto = Math.min(ATRASO_MAX_MS, ATRASO_BASE_MS * 2 ** Math.max(0, tentativa - 1));
  return Math.round(teto * (0.5 + aleatorio() / 2));
}

/** Persist first, then let the sync send it. */
export async function enfileirarCaptura(rascunho: Rascunho, fotos: Blob[]): Promise<ItemFila> {
  const item = await salvarNovo(rascunho, fotos);
  emitir(EVENTO_FILA);
  emitir(EVENTO_NOVA);
  return item;
}

const extensao = (b: Blob): string => (b.type === "image/png" ? "png" : "jpg");

/** Sends one item through upload -> QR -> upload QR -> POST /captura, saving progress. */
export async function enviarItem(item: ItemFila, op: OpcoesSync): Promise<Etiqueta> {
  const uploader = op.uploader ?? uploaderPadrao();
  const gerarQR = op.gerarQR ?? gerarEtiqueta;
  const r = item.rascunho;

  // Photo 1 first: the QR points at it. Then the other photos and the QR
  // (generate + upload) run at the same time.
  const fotos = [...item.fotosEnviadas];
  const subirFoto = async (i: number) => {
    if (fotos[i]) return;
    const foto = item.fotos[i]!;
    fotos[i] = await uploader(foto, `foto-${i + 1}.${extensao(foto)}`, op.token);
    await atualizarItem(item.id, { fotosEnviadas: [...fotos] });
  };
  await subirFoto(0);
  const fotoUrl = fotos[0]!;

  let png = item.qrPng;
  let qrCodeUrl = item.qrCodeUrl;
  const subirQR = async () => {
    if (qrCodeUrl) return;
    if (!png) {
      png = await gerarQR(
        {
          foto: item.fotos[0]!,
          sku: r.sku,
          nome: r.nome,
          categoria: r.categoria,
          precoCentavos: r.precoCentavos,
          locacao: r.locacao,
          alvo: fotoUrl,
        },
        op.token,
      );
      await atualizarItem(item.id, { qrPng: png });
    }
    qrCodeUrl = await uploader(png, "qrcode.png", op.token);
    await atualizarItem(item.id, { qrCodeUrl });
  };
  const resultados = await Promise.allSettled([subirQR(), ...item.fotos.slice(1).map((_, i) => subirFoto(i + 1))]);
  const falhas = resultados.filter((x): x is PromiseRejectedResult => x.status === "rejected").map((x) => x.reason as unknown);
  if (falhas.length > 0) {
    // a 401 or a validation error decides the status over a transient one
    const peso = (e: unknown) => (e instanceof ErroSync ? { autenticacao: 0, permanente: 1, transitoria: 2 }[e.tipo] : 3);
    throw falhas.sort((a, b) => peso(a) - peso(b))[0];
  }
  if (!qrCodeUrl) throw new Error("QR Code não foi enviado.");

  const resp = await buscar(
    apiUrl("/api/v1/capturas"),
    {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Idempotency-Key": item.requestId,
        // event time: an offline capture keeps the time it was taken, not when it synced
        "X-Captured-At": new Date(item.criadoEm).toISOString(),
        ...cabecalhoAuth(op.token),
      },
      body: JSON.stringify(montarPayload(r, { requestId: item.requestId, fotos, qrCodeUrl })),
    },
    "captura",
  );
  if (!resp.ok && resp.status !== 409) throw await erroDaResposta(resp, "captura");

  return {
    requestId: item.requestId,
    criadoEm: item.criadoEm,
    categoria: r.categoria,
    sku: r.sku,
    nome: r.nome,
    png: png ?? new Blob([], { type: "image/png" }),
    qrCodeUrl,
    fotoUrl,
  };
}

/** Records a failed try and returns the new status. */
export async function registrarFalha(id: string, erro: unknown, op: Pick<OpcoesSync, "agora" | "aleatorio"> = {}): Promise<StatusFila> {
  const item = await obterItem(id);
  if (!item) throw new Error(`A captura ${id} sumiu da fila depois da falha.`);
  const tipo = erro instanceof ErroSync ? erro.tipo : "transitoria";
  const tentativas = tipo === "transitoria" ? item.tentativas + 1 : item.tentativas;
  const status: StatusFila =
    tipo === "autenticacao" ? "AUTH_REQUIRED" : tipo === "permanente" ? "REJECTED" : tentativas >= MAX_TENTATIVAS ? "RETRY_EXHAUSTED" : "PENDING";
  const agora = (op.agora ?? Date.now)();
  await atualizarItem(id, {
    tentativas,
    status,
    proximaTentativaEm: status === "PENDING" ? agora + atrasoComJitter(tentativas, op.aleatorio) : 0,
    ultimoErro: erro instanceof Error ? erro.message : String(erro),
    errosCampos: erro instanceof ErroSync && erro.erros.length > 0 ? erro.erros : undefined,
  });
  return status;
}

async function passada(op: OpcoesSync): Promise<ResultadoSync> {
  const res = vazio();
  const agora = (op.agora ?? Date.now)();
  for (const item of await listarFila()) {
    if (item.status !== "PENDING" || (!op.forcar && item.proximaTentativaEm > agora)) continue;
    emEnvio.add(item.id);
    emitir(EVENTO_FILA);
    try {
      const etiqueta = await enviarItem(item, op);
      await removerItem(item.id);
      await salvarEtiqueta(etiqueta).catch(() => undefined); // label cache is best effort
      res.enviadas++;
      emitir(EVENTO_SINCRONIZADA, etiqueta);
    } catch (e) {
      const status = await registrarFalha(item.id, e, op);
      res.falhas++;
      if (status === "REJECTED") res.rejeitadas++;
      if (status === "RETRY_EXHAUSTED") res.esgotadas++;
      if (status === "AUTH_REQUIRED") {
        res.autenticacao++;
        emitir(EVENTO_AUTENTICACAO);
        break; // every other item would get the same 401: wait for a new token
      }
    } finally {
      emEnvio.delete(item.id);
      emitir(EVENTO_FILA);
    }
  }
  return res;
}

let emAndamento: Promise<ResultadoSync> | undefined;

interface Travas {
  request<T>(nome: string, opcoes: { ifAvailable: boolean }, cb: (trava: unknown) => Promise<T>): Promise<T>;
}

function travas(): Travas | undefined {
  if (typeof navigator === "undefined") return undefined;
  return (navigator as Navigator & { locks?: Travas }).locks;
}

/** One pass at a time in this tab (single-flight) and in all tabs (Web Locks). */
export function sincronizarFila(op: OpcoesSync): Promise<ResultadoSync> {
  if (typeof navigator !== "undefined" && navigator.onLine === false) return Promise.resolve(vazio(true));
  emAndamento ??= (async () => {
    try {
      const l = travas();
      if (!l) return await passada(op);
      return await l.request(NOME_TRAVA, { ifAvailable: true }, async (trava) => (trava ? passada(op) : vazio(true)));
    } finally {
      emAndamento = undefined;
    }
  })();
  return emAndamento;
}

/** After a new login: AUTH_REQUIRED items go back to PENDING. */
export async function retomarAutenticacao(): Promise<number> {
  const presos = (await listarFila()).filter((i) => i.status === "AUTH_REQUIRED");
  for (const i of presos) await atualizarItem(i.id, { status: "PENDING", proximaTentativaEm: 0 });
  if (presos.length > 0) emitir(EVENTO_FILA);
  return presos.length;
}

/** Manual retry of a REJECTED / RETRY_EXHAUSTED item (after fixing the cause). */
export async function tentarDeNovo(id: string): Promise<void> {
  await atualizarItem(id, { status: "PENDING", tentativas: 0, proximaTentativaEm: 0, ultimoErro: undefined, errosCampos: undefined });
  emitir(EVENTO_FILA);
}

export async function descartar(id: string): Promise<void> {
  await removerItem(id);
  emitir(EVENTO_FILA);
}

/** Next time a PENDING item is due, or undefined. */
export async function proximoVencimento(): Promise<number | undefined> {
  const datas = (await listarFila()).filter((i) => i.status === "PENDING").map((i) => i.proximaTentativaEm);
  return datas.length > 0 ? Math.min(...datas) : undefined;
}

/**
 * Keeps the queue moving while the page is open: on start (resuming
 * AUTH_REQUIRED, since a token was just given), when back online, when a
 * capture is queued, when the tab becomes visible, and at the next backoff time.
 */
export function registrarSyncOnline(op: OpcoesSync): () => void {
  let ativo = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let rodando = false;
  let denovo = false;

  const agendar = async () => {
    if (!ativo) return;
    const quando = await proximoVencimento();
    if (!ativo || quando === undefined) return;
    if (timer !== undefined) clearTimeout(timer);
    timer = setTimeout(rodar, Math.max(0, quando - (op.agora ?? Date.now)()));
  };

  const rodar = () => {
    if (!ativo) return;
    if (rodando) {
      denovo = true;
      return;
    }
    rodando = true;
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
    void sincronizarFila(op)
      .catch((e: unknown) => console.error("Falha ao sincronizar a fila:", e))
      .finally(() => {
        rodando = false;
        if (denovo && ativo) {
          denovo = false;
          rodar();
          return;
        }
        void agendar().catch(() => undefined);
      });
  };

  const aoFicarVisivel = () => {
    if (document.visibilityState === "visible") rodar();
  };

  window.addEventListener("online", rodar);
  window.addEventListener(EVENTO_NOVA, rodar);
  document.addEventListener("visibilitychange", aoFicarVisivel);
  void retomarAutenticacao()
    .catch(() => 0)
    .then(rodar);

  return () => {
    ativo = false;
    if (timer !== undefined) clearTimeout(timer);
    window.removeEventListener("online", rodar);
    window.removeEventListener(EVENTO_NOVA, rodar);
    document.removeEventListener("visibilitychange", aoFicarVisivel);
  };
}

export const abaDe = (slug: string): string => categoriaPorSlug(slug)?.aba ?? slug;

function avisarEtiquetasRemovidas(ids: string[]): void {
  if (ids.length === 0) return;
  emitir(EVENTO_ETIQUETAS_REMOVIDAS, ids);
  emitir(EVENTO_FILA);
}

/**
 * Drops cached labels whose capture is no longer on the server (removed in a
 * cleanup). Only acts on a clear answer from the API: offline or an error
 * keeps every label. Returns how many were dropped.
 */
export async function reconciliarEtiquetas(token: string): Promise<number> {
  const etiquetas = await listarEtiquetas();
  if (etiquetas.length === 0) return 0;
  const existentes = await capturasExistentes(token, etiquetas.map((e) => e.requestId));
  if (!existentes) return 0;
  const sumiram = etiquetas.map((e) => e.requestId).filter((id) => !existentes.has(id.toLowerCase()));
  await removerEtiquetas(sumiram);
  avisarEtiquetasRemovidas(sumiram);
  return sumiram.length;
}

/** "Sair": labels leave the device; captures not sent yet stay in the queue. */
export async function limparEtiquetasLocais(): Promise<void> {
  const ids = (await listarEtiquetas()).map((e) => e.requestId);
  await removerEtiquetas(ids);
  avisarEtiquetasRemovidas(ids);
}
