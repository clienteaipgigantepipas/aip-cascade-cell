// Photo and QR upload. Production: Upstash Blob through the PWA /api/upload
// (same as AIP-CASCADE). Development: presign on the Go API + PUT.
import { BlobError, upload as enviarUpstash } from "@upstash/blob/browser";

import { apiUrl, provedorUpload } from "./config";
import { LIMITES, PREFIXO_BLOB } from "./contracts/catalogo";
import { urlBlobValida } from "./contracts/texto";
import { ErroSync, buscar, cabecalhoAuth, classificar, comPrazo, erroDaResposta } from "./http";

/** A 2 MiB photo on a slow mobile link needs more than an API call. */
export const TIMEOUT_UPLOAD_MS = 120_000;

export type Uploader = (arquivo: Blob, nome: string, token: string) => Promise<string>;

/** Public URL the capture contract accepts: https, /captures/..., no query or port. */
export function urlPublicaValida(u: unknown): u is string {
  if (typeof u !== "string") return false;
  try {
    return urlBlobValida(u, LIMITES.urlMax, PREFIXO_BLOB, [new URL(u).hostname]);
  } catch {
    return false;
  }
}

const respostaInvalida = (etapa: "presign" | "upload") =>
  new ErroSync("O storage devolveu uma URL fora do padrão /captures/ em https.", 0, etapa, "permanente");

export const uploadPresign: Uploader = async (arquivo, nome, token) => {
  const tipo = arquivo.type || "image/jpeg";
  const r = await buscar(
    apiUrl("/api/v1/presign"),
    {
      method: "POST",
      headers: { "Content-Type": "application/json", ...cabecalhoAuth(token) },
      body: JSON.stringify({ filename: nome, contentType: tipo, size: arquivo.size }),
    },
    "presign",
  );
  if (!r.ok) throw await erroDaResposta(r, "presign");
  const dados = (await r.json()) as { url?: unknown; publicUrl?: unknown };
  if (typeof dados.url !== "string" || !urlPublicaValida(dados.publicUrl)) throw respostaInvalida("presign");
  const put = await buscar(dados.url, { method: "PUT", headers: { "Content-Type": tipo }, body: arquivo }, "upload", TIMEOUT_UPLOAD_MS);
  if (!put.ok) throw await erroDaResposta(put, "upload");
  return dados.publicUrl;
};

export const uploadUpstash: Uploader = async (arquivo, nome, token) => {
  const file = new File([arquivo], nome, { type: arquivo.type || "image/jpeg" });
  let resultado;
  try {
    resultado = await comPrazo(
      enviarUpstash(file, {
        route: "/api/upload",
        headers: async (): Promise<Record<string, string>> => ({ authorization: `Bearer ${token}` }),
      }).done,
      "upload",
      TIMEOUT_UPLOAD_MS,
    );
  } catch (e) {
    if (e instanceof ErroSync) throw e;
    if (BlobError.is(e)) {
      // the browser SDK reports many causes as 503 (route down, missing token, bucket CORS): keep its message
      const detalhe = e.message ? `: ${e.message}` : "";
      throw new ErroSync(`Falha ao enviar a foto (HTTP ${e.status})${detalhe}`, e.status, "upload", classificar(e.status, "upload"));
    }
    throw new ErroSync(`Sem conexão ao enviar a foto: ${e instanceof Error ? e.message : String(e)}`, 0, "upload", "transitoria");
  }
  const dados = resultado.data as { publicUrl?: unknown } | null | undefined;
  if (!urlPublicaValida(dados?.publicUrl)) throw respostaInvalida("upload");
  return dados.publicUrl;
};

export const uploaderPadrao = (): Uploader => (provedorUpload() === "upstash" ? uploadUpstash : uploadPresign);
