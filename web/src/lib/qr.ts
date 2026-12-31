// Label/QR from the qr-service (Pillow). The 1st photo goes as a file, so the
// service never downloads anything for the PWA (no SSRF surface).
import { qrUrl } from "./config";
import { ErroSync, buscar, cabecalhoAuth, comPrazo, erroDaResposta } from "./http";
import { ehPng } from "./imagem";

export type ModoQR = "label" | "qr_only";

export interface PedidoEtiqueta {
  foto: Blob;
  sku: string;
  nome: string;
  categoria: string;
  precoCentavos: number | null;
  locacao: string;
  /** Where the QR points: the public URL of the 1st photo. */
  alvo: string;
  modo?: ModoQR;
}

export type GeradorQR = (p: PedidoEtiqueta, token: string) => Promise<Blob>;

export const gerarEtiqueta: GeradorQR = async (p, token) => {
  const form = new FormData();
  const ext = p.foto.type === "image/png" ? "png" : "jpg";
  form.append("imagem", p.foto, `foto-1.${ext}`);
  form.append("sku", p.sku);
  form.append("nome", p.nome);
  form.append("categoria", p.categoria);
  if (p.precoCentavos != null) form.append("preco_centavos", String(p.precoCentavos));
  form.append("locacao", p.locacao);
  form.append("target_url", p.alvo);
  form.append("mode", p.modo ?? "label");
  form.append("ecc", "H");
  const r = await buscar(qrUrl("/qr/generate"), { method: "POST", headers: cabecalhoAuth(token), body: form }, "qr");
  if (!r.ok) throw await erroDaResposta(r, "qr");
  const png = await comPrazo(r.blob(), "qr");
  if (!(await ehPng(png))) throw new ErroSync("O qr-service não devolveu um PNG.", 0, "qr", "transitoria");
  return png.type === "image/png" ? png : new Blob([png], { type: "image/png" });
};
