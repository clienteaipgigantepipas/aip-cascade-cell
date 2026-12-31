// Reads from the Go API: history, tabs and (admin) Google Sheets config.
import { apiUrl } from "./config";
import { ErroSync, buscar, cabecalhoAuth, erroDaResposta } from "./http";

export interface ResumoCaptura {
  id: string;
  request_id: string;
  categoria: string;
  tipo: string;
  sku: string;
  nome: string;
  locacao: string;
  preco_centavos: number | null;
  status: "PENDING" | "SYNCED" | "FAILED";
  sincronizacao: string;
  tentativas: number;
  foto_principal_url: string;
  qr_code_url?: string;
  created_at: string;
}

export interface PaginaHistorico {
  capturas: ResumoCaptura[];
  proximo?: string;
}

function ehResumo(v: unknown): v is ResumoCaptura {
  const r = v as ResumoCaptura;
  return typeof v === "object" && v !== null && typeof r.id === "string" && typeof r.sku === "string" && typeof r.created_at === "string";
}

/**
 * GET /api/v1/capturas/existentes: which request_ids are still stored.
 * Any failure (offline, older API without the route, 5xx) returns null, so the
 * caller never drops a local label on a doubt.
 */
export async function capturasExistentes(token: string, ids: string[]): Promise<Set<string> | null> {
  if (ids.length === 0) return new Set();
  try {
    const q = new URLSearchParams({ ids: ids.join(",") });
    const r = await buscar(apiUrl(`/api/v1/capturas/existentes?${q}`), { headers: cabecalhoAuth(token) }, "captura");
    if (!r.ok) return null;
    const dados = (await r.json()) as { existentes?: unknown };
    if (!Array.isArray(dados.existentes) || !dados.existentes.every((x) => typeof x === "string")) return null;
    return new Set((dados.existentes as string[]).map((x) => x.toLowerCase()));
  } catch {
    return null;
  }
}

/** GET /api/v1/capturas (most recent first, cursor in "antes"). */
export async function buscarHistorico(token: string, filtro: { categoria?: string; antes?: string; limite?: number } = {}): Promise<PaginaHistorico> {
  const q = new URLSearchParams();
  if (filtro.categoria) q.set("categoria", filtro.categoria);
  if (filtro.antes) q.set("antes", filtro.antes);
  if (filtro.limite) q.set("limite", String(filtro.limite));
  const sufixo = q.size > 0 ? `?${q}` : "";
  const r = await buscar(apiUrl(`/api/v1/capturas${sufixo}`), { headers: cabecalhoAuth(token) }, "captura");
  if (!r.ok) throw await erroDaResposta(r, "captura");
  const dados = (await r.json()) as { capturas?: unknown; proximo?: unknown };
  if (!Array.isArray(dados.capturas) || !dados.capturas.every(ehResumo)) {
    throw new ErroSync("Resposta inválida do histórico.", 0, "captura", "transitoria");
  }
  const pagina: PaginaHistorico = { capturas: dados.capturas };
  if (typeof dados.proximo === "string" && dados.proximo !== "") pagina.proximo = dados.proximo;
  return pagina;
}

/** Checks the token against the API: null when accepted, else the reason. */
export async function verificarToken(token: string): Promise<string | null> {
  try {
    const r = await fetch(apiUrl("/api/v1/abas"), { headers: cabecalhoAuth(token) });
    if (r.status === 401) {
      return "A API recusou o token (assinatura inválida): ele foi gerado com um JWT_SECRET diferente do que está no servidor. Gere outro com o mint-token usando o JWT_SECRET atual.";
    }
    if (r.status === 403) return "Este token não tem permissão para usar o balcão (papel sem acesso).";
    if (r.status === 404) return "A API não foi encontrada (HTTP 404). Confira o API_PROXY_TARGET na Vercel.";
    return null;
  } catch {
    return null; // offline: keep working with the queue
  }
}

export interface ConfigGoogle {
  habilitado: boolean;
  spreadsheet_id?: string;
  atualizado_em?: string;
}

const URL_CONFIG = "/api/v1/google-spreadsheet-config";

export async function lerConfigGoogle(token: string): Promise<ConfigGoogle> {
  const r = await buscar(apiUrl(URL_CONFIG), { headers: cabecalhoAuth(token) }, "captura");
  if (!r.ok) throw await erroDaResposta(r, "captura");
  return (await r.json()) as ConfigGoogle;
}

export async function salvarConfigGoogle(token: string, spreadsheetId: string, credencialJSON: string): Promise<ConfigGoogle> {
  const r = await buscar(
    apiUrl(URL_CONFIG),
    {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...cabecalhoAuth(token) },
      body: JSON.stringify({ spreadsheet_id: spreadsheetId, service_account_json: credencialJSON }),
    },
    "captura",
  );
  if (!r.ok) throw await erroDaResposta(r, "captura");
  return (await r.json()) as ConfigGoogle;
}

export async function desativarConfigGoogle(token: string): Promise<void> {
  const r = await buscar(apiUrl(URL_CONFIG), { method: "DELETE", headers: cabecalhoAuth(token) }, "captura");
  if (!r.ok) throw await erroDaResposta(r, "captura");
}

/** Development token from the Go API (DEV_MODE, loopback only). */
export async function tokenDeDesenvolvimento(): Promise<string | null> {
  try {
    const r = await fetch(apiUrl("/api/v1/dev/token?papel=admin"));
    if (!r.ok) return null;
    const d = (await r.json()) as { token?: unknown };
    return typeof d.token === "string" && d.token !== "" ? d.token : null;
  } catch {
    return null;
  }
}
