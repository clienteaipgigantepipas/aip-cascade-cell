// Helpers for the end-to-end tests (real stack started by playwright.config.ts).
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { readFileSync } from "node:fs";
import path from "node:path";

import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";
import jsQR from "jsqr";
import JSZip from "jszip";
import { PNG } from "pngjs";

const aqui = import.meta.dirname;
const raiz = path.resolve(aqui, "..", "..");
export const E2E = process.env.E2E_DIR ?? path.join(raiz, "tmp", "e2e");
export const SEGREDO = process.env.JWT_SECRET ?? "e2e-segredo-de-teste-com-mais-de-32-bytes-0123456789";
export const API = "http://127.0.0.1:18080";
export const FOTOS = "https://fotos.e2e.test";
export const fixture = (nome: string) => path.join(aqui, "fixtures", nome);

export type Papel = "operador" | "tecnico" | "admin";

/** A real token from cmd/mint-token (the same binary the shop uses). */
export function token(papel: Papel, segredo = SEGREDO): string {
  return execFileSync(path.join(E2E, "bin", "mint-token.exe"), ["-sub", randomUUID(), "-role", papel, "-days", "1"], {
    env: { ...process.env, JWT_SECRET: segredo },
    encoding: "utf8",
  }).trim();
}

/** Opens the app already logged in, and serves the public photo host from the API's local storage. */
export async function abrir(page: Page, papel: Papel | null, tokenPronto?: string): Promise<void> {
  await page.route(`${FOTOS}/**`, async (rota) => {
    const caminho = new URL(rota.request().url()).pathname;
    const r = await fetch(`${API}${caminho}`);
    await rota.fulfill({ status: r.status, headers: { "content-type": r.headers.get("content-type") ?? "" }, body: Buffer.from(await r.arrayBuffer()) });
  });
  const t = tokenPronto ?? (papel ? token(papel) : null);
  if (t) await page.addInitScript((v) => { if (!sessionStorage.getItem("e2e")) { sessionStorage.setItem("e2e", "1"); localStorage.setItem("aipcell_token", v); } }, t);
  await page.goto("/");
  await expect(page.getByText("AIP CASCADE CELL").first()).toBeVisible();
}

export const visivel = (l: Locator) => l.filter({ visible: true }).first();
export const botaoSalvar = (page: Page) => visivel(page.getByRole("button", { name: "Salvar e gerar QR" }));
export const ehDesktop = (info: TestInfo) => info.project.name.startsWith("desktop");

/** Adds a photo the way each layout does: camera on the phone, file chooser on the desktop. */
export async function adicionarFoto(page: Page, info: TestInfo, arquivo: string): Promise<void> {
  if (ehDesktop(info)) {
    const escolha = page.waitForEvent("filechooser");
    await page.getByRole("button", { name: "Escolher arquivo" }).click();
    await (await escolha).setFiles(arquivo);
  } else {
    await page.locator("#camera-captura").setInputFiles(arquivo);
  }
}

/** No page-level horizontal scroll and no element sticking out on the right
 * (the category row scrolls on purpose on the phone). */
export async function semRolagemHorizontal(page: Page): Promise<void> {
  const r = await page.evaluate(() => {
    const largura = document.documentElement.clientWidth;
    const fora = [...document.querySelectorAll("body *")]
      .filter((e) => {
        const b = e.getBoundingClientRect();
        if (b.width === 0 || b.height === 0 || b.right <= largura + 1) return false;
        // content inside its own scroller (category row, wide table) does not move the page
        for (let p = e.parentElement; p && p !== document.body; p = p.parentElement) {
          if (["auto", "scroll", "hidden", "clip"].includes(getComputedStyle(p).overflowX)) return false;
        }
        return true;
      })
      .map((e) => `${e.tagName.toLowerCase()}.${String(e.getAttribute("class") ?? "").slice(0, 50)}`);
    return { scroll: document.documentElement.scrollWidth, largura, fora: fora.slice(0, 5) };
  });
  expect(r.fora, "elementos passando da borda direita").toEqual([]);
  expect(r.scroll).toBeLessThanOrEqual(r.largura);
}

/** Reads the label PNG through the "Baixar PNG" button and decodes its QR. */
export async function baixarEtiqueta(page: Page): Promise<{ largura: number; altura: number; qr: string }> {
  const download = page.waitForEvent("download");
  await visivel(page.getByRole("link", { name: "Baixar PNG" })).click();
  const arquivo = await (await download).path();
  const bytes = readFileSync(arquivo);
  expect(bytes.subarray(0, 8)).toEqual(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]));
  const png = PNG.sync.read(bytes);
  const qr = jsQR(new Uint8ClampedArray(png.data), png.width, png.height);
  expect(qr, "QR Code legível na etiqueta").not.toBeNull();
  return { largura: png.width, altura: png.height, qr: qr!.data };
}

/** Rows of one tab of the local spreadsheet the worker writes (inline or shared strings). */
export async function linhasDaAba(aba: string): Promise<string[][]> {
  let zip: JSZip;
  try {
    zip = await JSZip.loadAsync(readFileSync(path.join(E2E, "planilha.xlsx")));
  } catch {
    return []; // mid-write (atomic rename on Windows): try again
  }
  const texto = async (n: string) => (await zip.file(n)?.async("string")) ?? "";
  const des = (s: string) => s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, "&");
  const compartilhadas = [...(await texto("xl/sharedStrings.xml")).matchAll(/<si>([\s\S]*?)<\/si>/g)].map((m) =>
    des([...m[1]!.matchAll(/<t[^>]*>([^<]*)<\/t>/g)].map((t) => t[1]).join("")),
  );
  const livro = await texto("xl/workbook.xml");
  const rels = await texto("xl/_rels/workbook.xml.rels");
  const folha = [...livro.matchAll(/<sheet [^>]*name="([^"]+)"[^>]*r:id="([^"]+)"/g)].find((m) => des(m[1]!) === aba);
  if (!folha) return [];
  const alvo = new RegExp(`Id="${folha[2]}"[^>]*Target="([^"]+)"|Target="([^"]+)"[^>]*Id="${folha[2]}"`).exec(rels);
  const xml = await texto(`xl/${(alvo?.[1] ?? alvo?.[2] ?? "").replace(/^\/?xl\//, "")}`);
  const col = (ref: string) => [...ref.replace(/\d+/g, "")].reduce((n, c) => n * 26 + c.charCodeAt(0) - 64, 0) - 1;
  return [...xml.matchAll(/<row [^>]*>([\s\S]*?)<\/row>/g)].map((linha) => {
    const valores: string[] = [];
    for (const c of linha[1]!.matchAll(/<c r="([A-Z]+\d+)"([^>]*?)(?:\/>|>([\s\S]*?)<\/c>)/g)) {
      const corpo = c[3] ?? "";
      const v = /<v>([^<]*)<\/v>/.exec(corpo)?.[1];
      const inline = /<is>[\s\S]*?<t[^>]*>([^<]*)<\/t>/.exec(corpo)?.[1];
      valores[col(c[1]!)] = /t="s"/.test(c[2]!) && v !== undefined ? compartilhadas[Number(v)]! : des(inline ?? v ?? "");
    }
    return Array.from(valores, (x) => x ?? "");
  });
}

/** Waits until the worker appended the row with this request id. */
export async function esperarLinha(aba: string, requestId: string): Promise<string[]> {
  let achada: string[] | undefined;
  await expect
    .poll(async () => {
      achada = (await linhasDaAba(aba)).find((l) => l[13] === requestId);
      return Boolean(achada);
    }, { timeout: 30_000, message: `linha ${requestId} na aba ${aba}` })
    .toBe(true);
  return achada!;
}

/** request_id of the newest capture (from the API history, as the shop sees it). */
export async function ultimaCaptura(t: string, sku: string): Promise<{ request_id: string; qr_code_url?: string; fotos?: string[] }> {
  let achada: { request_id: string } | undefined;
  await expect
    .poll(async () => {
      const r = await fetch(`${API}/api/v1/capturas?limite=50`, { headers: { Authorization: `Bearer ${t}` } });
      const { capturas } = (await r.json()) as { capturas: { request_id: string; sku: string }[] };
      achada = capturas.find((c) => c.sku === sku);
      return Boolean(achada);
    }, { timeout: 20_000 })
    .toBe(true);
  return achada!;
}

export const skuUnico = (prefixo: string, info: TestInfo) => `${prefixo}-${info.project.name.startsWith("desktop") ? "D" : "M"}${Date.now().toString(36).slice(-5).toUpperCase()}`;
