// Local export of the queue. CSV: Excel pt-BR friendly (BOM, ";", CRLF),
// every cell that could run as a formula is neutralized (CSV injection), and
// lone surrogates become U+FFFD so the file is always valid UTF-8.
import { categoriaPorSlug } from "./contracts/catalogo";
import type { ItemFila } from "./fila/db";
import { formatarCentavos } from "./rascunho";

const INICIO_PERIGOSO = /^[=+\-@\t\r|%]/;

export function utf8Valido(s: string): string {
  return s.replace(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g, "\uFFFD");
}

/** Cell text safe for spreadsheets: =, +, -, @, tab, CR, | and % get a leading apostrophe. */
export function celulaSegura(v: unknown): string {
  let s = utf8Valido(v === null || v === undefined ? "" : String(v));
  if (INICIO_PERIGOSO.test(s)) s = `'${s}`;
  return s;
}

function campoCSV(v: unknown): string {
  const s = celulaSegura(v);
  return /[;"\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export const COLUNAS_EXPORT = [
  "request_id",
  "status",
  "aba",
  "sku",
  "nome",
  "locacao",
  "preco",
  "tentativas",
  "ultimo_erro",
  "criado_em",
] as const;

function linha(i: ItemFila): Record<(typeof COLUNAS_EXPORT)[number], string | number> {
  const r = i.rascunho;
  return {
    request_id: i.requestId,
    status: i.status,
    aba: categoriaPorSlug(r.categoria)?.aba ?? r.categoria,
    sku: r.sku,
    nome: r.nome,
    locacao: r.locacao,
    preco: r.precoCentavos === null ? "" : formatarCentavos(r.precoCentavos),
    tentativas: i.tentativas,
    ultimo_erro: i.ultimoErro ?? "",
    criado_em: new Date(i.criadoEm).toISOString(),
  };
}

export function filaParaCSV(itens: readonly ItemFila[]): string {
  const linhas = [COLUNAS_EXPORT.join(";")];
  for (const i of itens) {
    const l = linha(i);
    linhas.push(COLUNAS_EXPORT.map((c) => campoCSV(l[c])).join(";"));
  }
  return "\uFEFF" + linhas.join("\r\n") + "\r\n";
}

/** JSON without photos (bytes stay on the device); text fields neutralized the same way. */
export function filaParaJSON(itens: readonly ItemFila[]): string {
  const dados = itens.map((i) => {
    const l = linha(i);
    return Object.fromEntries(Object.entries(l).map(([k, v]) => [k, typeof v === "number" ? v : celulaSegura(v)]));
  });
  return JSON.stringify({ exportado_em: new Date().toISOString(), itens: dados }, null, 2);
}

export function baixarArquivo(conteudo: string | Blob, nome: string, tipo: string): void {
  const blob = typeof conteudo === "string" ? new Blob([conteudo], { type: `${tipo};charset=utf-8` }) : conteudo;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = nome;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
