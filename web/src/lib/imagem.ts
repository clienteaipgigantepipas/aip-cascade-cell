// Photo intake: real type by magic bytes (JPEG/PNG only) and the size limits
// of the qr-service and the API (2 MiB). Standard camera quality: photos over
// the limit or larger than MAX_LADO are re-encoded as JPEG, keeping proportion.
export const MAX_BYTES = 2 * 1024 * 1024;
export const MAX_LADO = 2048;
export const QUALIDADE_JPEG = 0.85;

async function inicio(b: Blob, n: number): Promise<Uint8Array> {
  return new Uint8Array(await b.slice(0, n).arrayBuffer());
}

export async function ehJpeg(b: Blob): Promise<boolean> {
  const x = await inicio(b, 3);
  return x.length === 3 && x[0] === 0xff && x[1] === 0xd8 && x[2] === 0xff;
}

const ASSINATURA_PNG = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];

export async function ehPng(b: Blob): Promise<boolean> {
  const x = await inicio(b, 8);
  return x.length === 8 && ASSINATURA_PNG.every((v, i) => x[i] === v);
}

export class FotoInvalida extends Error {
  override name = "FotoInvalida";
}

export interface Dimensoes {
  largura: number;
  altura: number;
}

/** Browser primitives, injected so tests run without a canvas. */
export interface Codificador {
  medir(b: Blob): Promise<Dimensoes>;
  reduzir(b: Blob, d: Dimensoes, qualidade: number): Promise<Blob>;
}

export function novasDimensoes(d: Dimensoes, maxLado = MAX_LADO): Dimensoes {
  const maior = Math.max(d.largura, d.altura);
  if (maior <= maxLado) return d;
  const f = maxLado / maior;
  return { largura: Math.max(1, Math.round(d.largura * f)), altura: Math.max(1, Math.round(d.altura * f)) };
}

export const codificadorNavegador: Codificador = {
  async medir(b) {
    const bmp = await createImageBitmap(b);
    const d = { largura: bmp.width, altura: bmp.height };
    bmp.close();
    return d;
  },
  async reduzir(b, d, qualidade) {
    // imageOrientation: from-image applies the EXIF rotation of phone photos.
    const bmp = await createImageBitmap(b, { imageOrientation: "from-image" });
    const canvas = document.createElement("canvas");
    canvas.width = d.largura;
    canvas.height = d.altura;
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new FotoInvalida("Este navegador não consegue processar a foto.");
    ctx.drawImage(bmp, 0, 0, d.largura, d.altura);
    bmp.close();
    return new Promise<Blob>((ok, falha) =>
      canvas.toBlob((r) => (r ? ok(r) : falha(new FotoInvalida("Não foi possível comprimir a foto."))), "image/jpeg", qualidade),
    );
  },
};

/** Accepts JPEG/PNG, returns a photo within MAX_BYTES and MAX_LADO. */
export async function prepararFoto(arquivo: Blob, cod: Codificador = codificadorNavegador): Promise<Blob> {
  const jpeg = await ehJpeg(arquivo);
  if (!jpeg && !(await ehPng(arquivo))) throw new FotoInvalida("Use uma foto JPEG ou PNG.");
  const tipo = jpeg ? "image/jpeg" : "image/png";
  let d: Dimensoes;
  try {
    d = await cod.medir(arquivo);
  } catch {
    throw new FotoInvalida("A foto está corrompida ou não pôde ser lida.");
  }
  const alvo = novasDimensoes(d);
  if (arquivo.size <= MAX_BYTES && alvo === d) {
    return arquivo.type === tipo ? arquivo : new Blob([arquivo], { type: tipo });
  }
  let atual = alvo;
  for (const q of [QUALIDADE_JPEG, 0.75, 0.65]) {
    const r = await cod.reduzir(arquivo, atual, q);
    if (r.size <= MAX_BYTES) return r.type === "image/jpeg" ? r : new Blob([r], { type: "image/jpeg" });
    atual = novasDimensoes(atual, Math.round(Math.max(atual.largura, atual.altura) * 0.8));
  }
  throw new FotoInvalida("A foto continua maior que 2 MB mesmo comprimida.");
}
