// Upstash Blob upload handler (same shape as AIP-CASCADE): JPEG/PNG up to
// 2 MiB (the qr-service and API limit), key captures/<uuid>/<name>, public URL.
import { BlobError, Bucket, uploadHandler } from "@upstash/blob";
import { randomUUID } from "node:crypto";

import { autenticarUpload } from "./uploadAuth";

export const MAX_BYTES = 2 * 1024 * 1024;
export const PADRAO_NOME = /^[A-Za-z0-9_-]{1,80}\.(jpg|jpeg|png)$/;

const ERROS_DO_CLIENTE = ["unauthorized", "forbidden", "invalid_input", "content_type_not_allowed", "too_large"];

function criar() {
  const token = process.env.UPSTASH_BLOB_TOKEN;
  if (!token) throw new Error("UPSTASH_BLOB_TOKEN é obrigatório para enviar fotos.");
  return uploadHandler({
    bucket: new Bucket({ token, enableTelemetry: false }),
    endpoint: "/api/upload",
    constraints: { maxSize: MAX_BYTES, contentTypes: ["image/jpeg", "image/png"] },
    context: autenticarUpload,
    onBeforeUpload: ({ file }) => {
      if (!PADRAO_NOME.test(file.name)) throw new BlobError("invalid_input", { message: "Nome de arquivo inválido." });
      return { path: `captures/${randomUUID()}/${file.name}` };
    },
    onUploadComplete: ({ path, url }) => {
      if (!url) throw new BlobError("invalid_input", { message: "O bucket do Upstash precisa ser público." });
      return { publicUrl: url, key: path };
    },
    onError: ({ error }) => {
      if (BlobError.is(error) && ERROS_DO_CLIENTE.includes(error.code)) return;
      console.error("Upload do Upstash falhou:", error);
    },
  });
}

let instancia: ReturnType<typeof criar> | undefined;

export function handlerUpload(): ReturnType<typeof criar> {
  instancia ??= criar();
  return instancia;
}

/** Tests: forget the cached handler. */
export function reiniciarHandler(): void {
  instancia = undefined;
}
