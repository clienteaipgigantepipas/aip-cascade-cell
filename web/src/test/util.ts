// Test helpers: unsigned JWTs (the client never verifies), image bytes and a fetch router.
import { vi } from "vitest";

const b64url = (o: unknown) => btoa(JSON.stringify(o)).replace(/=+$/, "").replace(/\+/g, "-").replace(/\//g, "_");

export function jwt(claims: Record<string, unknown> = {}): string {
  return `${b64url({ alg: "HS256", typ: "JWT" })}.${b64url({ sub: "11111111-1111-4111-8111-111111111111", role: "operador", exp: Math.floor(Date.now() / 1000) + 3600, ...claims })}.assinatura`;
}

export const BYTES_JPEG = [0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46];
export const BYTES_PNG = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00];

export const jpeg = (extra = 16, tipo = "image/jpeg") => new Blob([new Uint8Array([...BYTES_JPEG, ...new Array<number>(extra).fill(1)])], { type: tipo });
export const png = (extra = 16, tipo = "image/png") => new Blob([new Uint8Array([...BYTES_PNG, ...new Array<number>(extra).fill(2)])], { type: tipo });
export const arquivoJpeg = (nome = "foto.jpg") => new File([new Uint8Array([...BYTES_JPEG, 1, 2, 3])], nome, { type: "image/jpeg" });

export interface Chamada {
  url: string;
  metodo: string;
  init: RequestInit;
}

export type Rota = (url: string, init: RequestInit) => Response | Promise<Response>;

/** Installs a fetch that answers by the first rule whose prefix matches "METHOD url". */
export function rotear(regras: Record<string, Rota>): Chamada[] {
  const chamadas: Chamada[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (entrada: string | URL | Request, init: RequestInit = {}) => {
      const url = String(entrada instanceof Request ? entrada.url : entrada);
      const metodo = (init.method ?? "GET").toUpperCase();
      chamadas.push({ url, metodo, init });
      for (const [chave, rota] of Object.entries(regras)) {
        const [m, prefixo] = chave.split(" ") as [string, string];
        if (m === metodo && url.startsWith(prefixo)) return rota(url, init);
      }
      throw new TypeError(`sem rota para ${metodo} ${url}`);
    }),
  );
  return chamadas;
}

export const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });

export const respostaPng = () => new Response(new Uint8Array(BYTES_PNG), { status: 200, headers: { "Content-Type": "image/png" } });
