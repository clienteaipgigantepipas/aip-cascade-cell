// JWT kept in localStorage, as in AIP-CASCADE. The client only reads exp and
// role to drive the UI; the API and the qr-service verify the signature.
const CHAVE = "aipcell_token";

export type Papel = "operador" | "tecnico" | "admin";

interface Claims {
  exp?: unknown;
  sub?: unknown;
  role?: unknown;
}

function lerClaims(token: string): Claims | null {
  const partes = token.split(".");
  if (partes.length !== 3 || partes.some((p) => p === "")) return null;
  try {
    const b64 = partes[1]!.replace(/-/g, "+").replace(/_/g, "/");
    const json = atob(b64.padEnd(Math.ceil(b64.length / 4) * 4, "="));
    const claims: unknown = JSON.parse(json);
    return typeof claims === "object" && claims !== null ? (claims as Claims) : null;
  } catch {
    return null;
  }
}

/** Cleans a pasted token: "Bearer ", quotes and line breaks or spaces from copying. */
export function normalizarToken(bruto: string): string {
  return bruto
    .trim()
    .replace(/^bearer\s+/i, "")
    .replace(/^["']+|["']+$/g, "")
    .replace(/\s+/g, "");
}

const dataHora = (seg: number): string =>
  new Date(seg * 1000).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" });

/** Why the pasted text cannot be a usable token, or null when it looks fine. */
export function motivoTokenInvalido(token: string, agoraMs = Date.now()): string | null {
  if (token === "") return "Cole o token de acesso.";
  const partes = token.split(".");
  if (partes.length !== 3 || partes.some((p) => p === "")) {
    if (!token.includes(".") && token.length >= 32) {
      return "Isso parece o JWT_SECRET (o segredo do servidor), não um token. O token é gerado com o mint-token, começa com eyJ e tem dois pontos.";
    }
    return `Isso não é um token completo: o token tem 3 partes separadas por ponto e começa com eyJ (o texto colado tem ${partes.filter((p) => p !== "").length}). Copie de novo, inteiro.`;
  }
  const c = lerClaims(token);
  if (c === null) return "O token está corrompido (não deu para ler o conteúdo). Copie de novo, inteiro.";
  if (typeof c.exp !== "number" || !Number.isFinite(c.exp)) return "O token não tem data de validade (exp). Gere outro com o mint-token.";
  if (c.exp <= Math.floor(agoraMs / 1000)) return `O token venceu em ${dataHora(c.exp)}. Gere outro com o mint-token.`;
  if (papeisDoToken(token).length === 0) return "O token não tem um papel válido (operador, tecnico ou admin). Gere outro com o mint-token.";
  return null;
}

/** Valid = three parts, readable claims, exp in the future and a known role. */
export function tokenValido(token: string, agoraMs = Date.now()): boolean {
  return motivoTokenInvalido(token, agoraMs) === null;
}

export function papeisDoToken(token: string): Papel[] {
  const role = lerClaims(token)?.role;
  const lista = Array.isArray(role) ? role : [role];
  return lista.filter((r): r is Papel => r === "operador" || r === "tecnico" || r === "admin");
}

export const temPapel = (token: string, papel: Papel): boolean => papeisDoToken(token).includes(papel);

export function salvarToken(token: string): void {
  const t = token.trim();
  if (t === "") throw new Error("O token não pode ser vazio.");
  window.localStorage.setItem(CHAVE, t);
}

export function lerTokenValido(): string | null {
  if (typeof window === "undefined") return null;
  const t = window.localStorage.getItem(CHAVE);
  if (t === null) return null;
  if (!tokenValido(t)) {
    window.localStorage.removeItem(CHAVE);
    return null;
  }
  return t;
}

export function apagarToken(): void {
  if (typeof window !== "undefined") window.localStorage.removeItem(CHAVE);
}
