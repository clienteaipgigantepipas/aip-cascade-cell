// Text and URL rules: identical to internal/domain/texto.go and qr-service/app/contrato.py.

const ESPACOS = new Set<string>([
  " ", "\t", "\n", "\r", "\f", "\v", "\u00a0", "\u1680", "\u202f", "\u205f", "\u3000",
  ...Array.from({ length: 0x200a - 0x2000 + 1 }, (_, i) => String.fromCodePoint(0x2000 + i)),
]);
// – — ‘ ’ “ ” º ª: phone keyboards swap - and quotes for these on their own (anti false rejection)
const PONTUACAO_ROTULO = " ()[]./:_#+,&'\"-°\u2013\u2014\u2018\u2019\u201c\u201d\u00ba\u00aa";
const PONTUACAO_SKU = " ()./:_#+-";
const UUID = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;
const DATA = /^[0-9]{4}-[0-9]{2}-[0-9]{2}$/;
const HOST = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/;
const ESCAPE_RUIM = /%([^0-9A-Fa-f]|[0-9A-Fa-f][^0-9A-Fa-f]|[0-9A-Fa-f]?$)/;
const LETRA_OU_NUMERO = /^[\p{L}\p{N}]$/u;
const MARCA = /^\p{M}$/u;
const CONTROLE = /^\p{Cc}$/u;
const ESPACO_UNICODE = /^\s$/u;

export const ehEspaco = (ch: string): boolean => ESPACOS.has(ch);
export const tamanho = (s: string): number => [...s].length;

function apararEspacos(s: string): string {
  const cps = [...s];
  let inicio = 0;
  let fim = cps.length;
  while (inicio < fim && ehEspaco(cps[inicio]!)) inicio++;
  while (fim > inicio && ehEspaco(cps[fim - 1]!)) fim--;
  return cps.slice(inicio, fim).join("");
}

/** NFC, every whitespace run becomes one space, then trims. */
export function colapsar(s: string): string {
  const partes: string[] = [];
  let atual = "";
  for (const ch of s.normalize("NFC")) {
    if (ehEspaco(ch)) {
      if (atual) partes.push(atual);
      atual = "";
    } else {
      atual += ch;
    }
  }
  if (atual) partes.push(atual);
  return partes.join(" ");
}

/** NFC and trim, keeping inner line breaks. */
export function aparar(s: string): string {
  return apararEspacos(s.normalize("NFC").replaceAll("\r\n", "\n"));
}

export { apararEspacos };

const letraOuNumero = (ch: string): boolean => LETRA_OU_NUMERO.test(ch);

export function rotuloValido(s: string): boolean {
  const cps = [...s];
  if (cps.length === 0 || !letraOuNumero(cps[0]!)) return false;
  return cps.slice(1).every((ch) => letraOuNumero(ch) || MARCA.test(ch) || PONTUACAO_ROTULO.includes(ch));
}

export function skuValido(s: string): boolean {
  const cps = [...s];
  if (cps.length === 0 || !letraOuNumero(cps[0]!)) return false;
  return cps.slice(1).every((ch) => letraOuNumero(ch) || PONTUACAO_SKU.includes(ch));
}

export function semControle(s: string, permitidos = ""): boolean {
  return [...s].every((ch) => !CONTROLE.test(ch) || permitidos.includes(ch));
}

export const uuidValido = (s: string): boolean => UUID.test(s);

export function dataValida(s: string): boolean {
  if (!DATA.test(s) || s.startsWith("0000")) return false;
  const [a, m, d] = s.split("-").map(Number) as [number, number, number];
  const dt = new Date(0);
  dt.setUTCFullYear(a, m - 1, d);
  return dt.getUTCFullYear() === a && dt.getUTCMonth() === m - 1 && dt.getUTCDate() === d;
}

/** Brazilian number with DDD, optional +55; returns only the 10 or 11 digits. */
export function normalizarTelefone(s: string): string | null {
  let d = "";
  for (const ch of apararEspacos(s)) {
    if (ch >= "0" && ch <= "9") d += ch;
    else if (!" ()+-".includes(ch)) return null;
  }
  if ((d.length === 12 || d.length === 13) && d.startsWith("55")) d = d.slice(2);
  if ((d.length !== 10 && d.length !== 11) || d[0] === "0") return null;
  return d;
}

export function hostPermitido(host: string, hosts: readonly string[]): boolean {
  const h0 = host.toLowerCase();
  return hosts.some((entrada) => {
    const h = entrada.trim().toLowerCase();
    if (h.startsWith("*.")) return h0.endsWith("." + h.slice(2));
    return h !== "" && h0 === h;
  });
}

/**
 * https without userinfo, port, spaces or backslash. hosts null accepts any host.
 * The authority is read from the raw text (not new URL()) so the result is the
 * same as Go's and Python's parsers.
 */
/**
 * URL de arquivo no storage: host na allowlist, sem query/fragmento e caminho
 * prefixo + segmentos nao vazios, nenhum "." ou ".." (nem como %2e).
 */
export function urlBlobValida(raw: string, max: number, prefixo: string, hosts: readonly string[] | null): boolean {
  if (hosts === null || !urlHttpsValida(raw, max, hosts) || raw.includes("?") || raw.includes("#")) return false;
  const resto = raw.slice("https://".length);
  const inicio = resto.indexOf("/");
  if (inicio < 0 || !resto.slice(inicio).startsWith(prefixo)) return false;
  const caminho = resto.slice(inicio + prefixo.length);
  if (caminho === "") return false;
  return caminho.split("/").every((seg) => {
    const s = seg.toLowerCase().replaceAll("%2e", ".");
    return s !== "" && s !== "." && s !== "..";
  });
}

export function urlHttpsValida(raw: string, max: number, hosts: readonly string[] | null): boolean {
  if (tamanho(raw) > max || !raw.toLowerCase().startsWith("https://")) return false;
  for (const ch of raw) {
    if (ehEspaco(ch) || ESPACO_UNICODE.test(ch) || CONTROLE.test(ch) || ch === "\\") return false;
  }
  if (ESCAPE_RUIM.test(raw)) return false;
  const resto = raw.slice("https://".length);
  const fimAutoridade = resto.search(/[/?#]/);
  const autoridade = fimAutoridade === -1 ? resto : resto.slice(0, fimAutoridade);
  if (autoridade.includes("@") || autoridade.includes(":")) return false;
  const host = autoridade.toLowerCase();
  if (!HOST.test(host)) return false;
  return hosts === null ? true : hostPermitido(host, hosts);
}
