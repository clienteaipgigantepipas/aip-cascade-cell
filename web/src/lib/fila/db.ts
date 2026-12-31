// Offline queue in IndexedDB. A capture is written here BEFORE any network
// call, and keeps the URLs already uploaded so a retry never uploads twice.
// Blobs are stored as bytes (Safari and older engines lose Blobs in IDB).
import { openDB, type DBSchema, type IDBPDatabase } from "idb";

import type { ErroCampo } from "../contracts/captura";
import type { Rascunho } from "../rascunho";

export type StatusFila = "PENDING" | "AUTH_REQUIRED" | "REJECTED" | "RETRY_EXHAUSTED";

export interface ItemFila {
  id: string;
  requestId: string;
  criadoEm: number;
  rascunho: Rascunho;
  fotos: Blob[];
  status: StatusFila;
  tentativas: number;
  proximaTentativaEm: number;
  fotosEnviadas: string[];
  qrPng?: Blob;
  qrCodeUrl?: string;
  ultimoErro?: string;
  errosCampos?: ErroCampo[];
}

/** Label of a capture already in the API: kept to reprint without network. */
export interface Etiqueta {
  requestId: string;
  criadoEm: number;
  categoria: string;
  sku: string;
  nome: string;
  png: Blob;
  qrCodeUrl: string;
  fotoUrl: string;
}

interface Bytes {
  dados: ArrayBuffer;
  tipo: string;
}

type ItemGuardado = Omit<ItemFila, "fotos" | "qrPng"> & { fotos: Bytes[]; qrPng?: Bytes };
type EtiquetaGuardada = Omit<Etiqueta, "png"> & { png: Bytes };

interface Esquema extends DBSchema {
  fila: { key: string; value: ItemGuardado; indexes: { "por-criado": number } };
  etiquetas: { key: string; value: EtiquetaGuardada; indexes: { "por-criado": number } };
}

const NOME_BANCO = "aipcell-captura";
const VERSAO = 1;
export const MAX_ETIQUETAS = 30;

let banco: Promise<IDBPDatabase<Esquema>> | null = null;

function abrir(): Promise<IDBPDatabase<Esquema>> {
  banco ??= openDB<Esquema>(NOME_BANCO, VERSAO, {
    upgrade(db) {
      db.createObjectStore("fila", { keyPath: "id" }).createIndex("por-criado", "criadoEm");
      db.createObjectStore("etiquetas", { keyPath: "requestId" }).createIndex("por-criado", "criadoEm");
    },
  });
  return banco;
}

/** Tests: drop the cached connection (with a fresh fake IDBFactory). */
export async function fecharBanco(): Promise<void> {
  if (banco) (await banco).close();
  banco = null;
}

const paraBytes = async (b: Blob): Promise<Bytes> => ({ dados: await b.arrayBuffer(), tipo: b.type || "image/jpeg" });
const paraBlob = (b: Bytes): Blob => new Blob([b.dados], { type: b.tipo });

async function guardar(i: ItemFila): Promise<ItemGuardado> {
  const { fotos, qrPng, ...resto } = i;
  const g: ItemGuardado = { ...resto, fotos: await Promise.all(fotos.map(paraBytes)) };
  if (qrPng) g.qrPng = await paraBytes(qrPng);
  return g;
}

function ler(g: ItemGuardado): ItemFila {
  const { fotos, qrPng, ...resto } = g;
  const i: ItemFila = { ...resto, fotos: fotos.map(paraBlob) };
  if (qrPng) i.qrPng = paraBlob(qrPng);
  return i;
}

let ultimoCriado = 0;

export function novoId(): string {
  return crypto.randomUUID();
}

export async function salvarNovo(rascunho: Rascunho, fotos: Blob[]): Promise<ItemFila> {
  ultimoCriado = Math.max(Date.now(), ultimoCriado + 1);
  const item: ItemFila = {
    id: novoId(),
    requestId: novoId(),
    criadoEm: ultimoCriado,
    rascunho: structuredClone(rascunho),
    fotos,
    status: "PENDING",
    tentativas: 0,
    proximaTentativaEm: 0,
    fotosEnviadas: [],
  };
  const g = await guardar(item);
  await (await abrir()).put("fila", g);
  return item;
}

export async function listarFila(): Promise<ItemFila[]> {
  const todos = await (await abrir()).getAllFromIndex("fila", "por-criado");
  return todos.map(ler);
}

export async function obterItem(id: string): Promise<ItemFila | undefined> {
  const g = await (await abrir()).get("fila", id);
  return g ? ler(g) : undefined;
}

/** Fields to change; a key set to undefined removes the field. */
export type Alteracao = { [K in keyof Omit<ItemFila, "id" | "requestId" | "criadoEm" | "rascunho" | "fotos">]?: ItemFila[K] | undefined };

/** Merge in one transaction (blobs converted before it opens, so it never auto-commits). */
export async function atualizarItem(id: string, alt: Alteracao): Promise<void> {
  const { qrPng, ...resto } = alt;
  const mudanca: Record<string, unknown> = { ...resto };
  if (qrPng) mudanca.qrPng = await paraBytes(qrPng);
  const db = await abrir();
  const tx = db.transaction("fila", "readwrite");
  const atual = await tx.store.get(id);
  if (!atual) {
    tx.abort();
    await tx.done.catch(() => undefined);
    throw new Error(`A captura ${id} sumiu da fila durante o envio.`);
  }
  const novo = { ...atual, ...mudanca } as Record<string, unknown>;
  for (const [k, v] of Object.entries(alt)) if (v === undefined) delete novo[k];
  await tx.store.put(novo as ItemGuardado);
  await tx.done;
}

export async function removerItem(id: string): Promise<void> {
  await (await abrir()).delete("fila", id);
}

export async function contarFila(): Promise<number> {
  return (await abrir()).count("fila");
}

export async function salvarEtiqueta(e: Etiqueta): Promise<void> {
  const g: EtiquetaGuardada = { ...e, png: await paraBytes(e.png) };
  const db = await abrir();
  const tx = db.transaction("etiquetas", "readwrite");
  await tx.store.put(g);
  const chaves = await tx.store.index("por-criado").getAllKeys();
  for (const k of chaves.slice(0, Math.max(0, chaves.length - MAX_ETIQUETAS))) await tx.store.delete(k);
  await tx.done;
}

export async function removerEtiquetas(requestIds: string[]): Promise<void> {
  if (requestIds.length === 0) return;
  const tx = (await abrir()).transaction("etiquetas", "readwrite");
  for (const id of requestIds) await tx.store.delete(id);
  await tx.done;
}

/** Most recent first. */
export async function listarEtiquetas(): Promise<Etiqueta[]> {
  const todas = await (await abrir()).getAllFromIndex("etiquetas", "por-criado");
  return todas.reverse().map((g) => ({ ...g, png: paraBlob(g.png) }));
}
