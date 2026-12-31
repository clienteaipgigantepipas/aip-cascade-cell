// Endpoints. Empty base = same origin: next.config rewrites /api/v1, /presign,
// /captura and /qr to the Go API and the qr-service (no CORS in production).
const semBarraFinal = (s: string | undefined): string => (s ?? "").trim().replace(/\/+$/, "");

export const apiUrl = (caminho: string): string => `${semBarraFinal(process.env.NEXT_PUBLIC_API_BASE_URL)}${caminho}`;
export const qrUrl = (caminho: string): string => `${semBarraFinal(process.env.NEXT_PUBLIC_QR_BASE_URL)}${caminho}`;

export type ProvedorUpload = "upstash" | "presign";

/** upstash: PWA /api/upload (production, as AIP-CASCADE); presign: the Go API dev storage. */
export function provedorUpload(): ProvedorUpload {
  const v = process.env.NEXT_PUBLIC_UPLOAD_PROVIDER;
  if (v === "upstash" || v === "presign") return v;
  return process.env.NODE_ENV === "production" ? "upstash" : "presign";
}

export const NOME_LOJA = process.env.NEXT_PUBLIC_STORE_NAME?.trim() || "AIP CASCADE CELL";
