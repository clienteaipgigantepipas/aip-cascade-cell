// Auth of the PWA /api/upload route: the same HS256 JWT as the Go API
// (exp and sub required, role operador/tecnico/admin), as in AIP-CASCADE.
import { BlobError } from "@upstash/blob";
import { jwtVerify } from "jose";

const PAPEIS = new Set(["operador", "tecnico", "admin"]);
export const MIN_SEGREDO = 32;

function temPapel(role: unknown): boolean {
  if (typeof role === "string") return PAPEIS.has(role);
  return Array.isArray(role) && role.some((r) => typeof r === "string" && PAPEIS.has(r));
}

export async function autenticarUpload(request: Request): Promise<{ userId: string }> {
  const segredo = process.env.JWT_SECRET;
  if (!segredo || Buffer.byteLength(segredo, "utf8") < MIN_SEGREDO) {
    throw new BlobError("request_failed", { status: 500, message: "JWT_SECRET precisa ter pelo menos 32 bytes." });
  }
  const auth = request.headers.get("authorization") ?? "";
  const m = /^bearer\s+(.+)$/i.exec(auth.trim());
  if (!m) throw new BlobError("unauthorized");
  let payload;
  try {
    ({ payload } = await jwtVerify(m[1]!.trim(), Buffer.from(segredo, "utf8"), {
      algorithms: ["HS256"],
      requiredClaims: ["exp", "sub"],
    }));
  } catch {
    throw new BlobError("unauthorized");
  }
  if (typeof payload.sub !== "string" || payload.sub.trim() === "") throw new BlobError("unauthorized");
  if (!temPapel(payload.role)) throw new BlobError("forbidden");
  return { userId: payload.sub };
}
