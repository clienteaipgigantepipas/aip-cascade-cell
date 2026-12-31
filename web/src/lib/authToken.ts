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

/** Valid = three parts, readable claims and exp in the future. */
export function tokenValido(token: string, agoraMs = Date.now()): boolean {
  const c = lerClaims(token);
  return c !== null && typeof c.exp === "number" && Number.isFinite(c.exp) && c.exp > Math.floor(agoraMs / 1000);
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
