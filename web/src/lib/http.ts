// HTTP errors of the sync, classified like AIP-CASCADE: 401 waits for a new
// token, validation errors are never resent, the rest retries with backoff.
import type { ErroCampo } from "./contracts/captura";

export type Etapa = "presign" | "upload" | "qr" | "captura";
export type TipoFalha = "autenticacao" | "permanente" | "transitoria";

export class ErroSync extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly etapa: Etapa,
    readonly tipo: TipoFalha,
    readonly erros: ErroCampo[] = [],
  ) {
    super(message);
    this.name = "ErroSync";
  }
}

/** status 0 = no answer (offline, DNS, CORS, timeout). */
export function classificar(status: number, etapa: Etapa): TipoFalha {
  if (status === 401) return "autenticacao";
  if (status === 0 || status === 408 || status === 429 || status >= 500) return "transitoria";
  // A presigned PUT can fail because the URL expired: the next try asks for a new one.
  if (etapa === "upload" && status !== 413 && status !== 415) return "transitoria";
  return "permanente";
}

const ROTULO: Record<Etapa, string> = {
  presign: "autorizar o envio da foto",
  upload: "enviar a foto",
  qr: "gerar o QR Code",
  captura: "salvar a captura",
};

interface Problema {
  detail?: unknown;
  title?: unknown;
  erros?: unknown;
}

function errosDoProblema(v: unknown): ErroCampo[] {
  if (!Array.isArray(v)) return [];
  return v.filter(
    (e): e is ErroCampo =>
      typeof e === "object" && e !== null && typeof (e as ErroCampo).campo === "string" && typeof (e as ErroCampo).codigo === "string",
  );
}

/** Builds the error from a non-2xx answer, reading problem+json when present. */
export async function erroDaResposta(resp: Response, etapa: Etapa): Promise<ErroSync> {
  let detalhe = "";
  let erros: ErroCampo[] = [];
  try {
    const p = (await resp.json()) as Problema;
    if (typeof p.detail === "string") detalhe = p.detail;
    else if (typeof p.title === "string") detalhe = p.title;
    erros = errosDoProblema(p.erros);
  } catch {
    // not JSON: keep the status
  }
  const msg = `Falha ao ${ROTULO[etapa]} (HTTP ${resp.status})${detalhe ? `: ${detalhe}` : ""}`;
  return new ErroSync(msg, resp.status, etapa, classificar(resp.status, etapa), erros);
}

/** fetch that turns a network failure into a transient ErroSync. */
export async function buscar(url: string, init: RequestInit, etapa: Etapa): Promise<Response> {
  try {
    return await fetch(url, init);
  } catch (e) {
    const motivo = e instanceof Error ? e.message : String(e);
    throw new ErroSync(`Sem conexão ao ${ROTULO[etapa]}: ${motivo}`, 0, etapa, "transitoria");
  }
}

export const cabecalhoAuth = (token: string): Record<string, string> => ({ Authorization: `Bearer ${token}` });
