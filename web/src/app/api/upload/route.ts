import { handlerUpload } from "@/lib/server/upstashUploads";

export const runtime = "nodejs";

function indisponivel(erro: unknown): Response {
  console.error("Rota de upload indisponível:", erro);
  return Response.json({ error: "Envio de fotos indisponível no momento." }, { status: 503 });
}

export async function GET(request: Request): Promise<Response> {
  try {
    return await handlerUpload().GET(request);
  } catch (e) {
    return indisponivel(e);
  }
}

export async function POST(request: Request): Promise<Response> {
  try {
    return await handlerUpload().POST(request);
  } catch (e) {
    return indisponivel(e);
  }
}
