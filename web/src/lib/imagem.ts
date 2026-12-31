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

type Desenhavel = { fonte: CanvasImageSource; largura: number; altura: number; liberar: () => void };

/** <img> decode: browsers apply the EXIF rotation themselves (image-orientation: from-image). */
function carregarImg(b: Blob): Promise<Desenhavel> {
  const url = URL.createObjectURL(b);
  return new Promise((ok, falha) => {
    const img = new Image();
    img.onload = () => ok({ fonte: img, largura: img.naturalWidth, altura: img.naturalHeight, liberar: () => URL.revokeObjectURL(url) });
    img.onerror = () => {
      URL.revokeObjectURL(url);
      falha(new Error("o navegador não decodificou a imagem"));
    };
    img.src = url;
  });
}

/**
 * Decodes for drawing. createImageBitmap with EXIF rotation first; some phone
 * browsers reject that option or createImageBitmap itself, so fall back to the
 * plain call and then to an <img>.
 */
async function decodificar(b: Blob): Promise<Desenhavel> {
  const tentativas: (() => Promise<Desenhavel>)[] = [];
  if (typeof createImageBitmap === "function") {
    const deBitmap = (bmp: ImageBitmap): Desenhavel => ({ fonte: bmp, largura: bmp.width, altura: bmp.height, liberar: () => bmp.close() });
    tentativas.push(async () => deBitmap(await createImageBitmap(b, { imageOrientation: "from-image" })));
    tentativas.push(async () => deBitmap(await createImageBitmap(b)));
  }
  tentativas.push(() => carregarImg(b));
  let ultimo: unknown;
  for (const t of tentativas) {
    try {
      return await t();
    } catch (e) {
      ultimo = e;
    }
  }
  throw ultimo instanceof Error ? ultimo : new Error(String(ultimo));
}

export const codificadorNavegador: Codificador = {
  async medir(b) {
    const img = await decodificar(b);
    const d = { largura: img.largura, altura: img.altura };
    img.liberar();
    return d;
  },
  async reduzir(b, d, qualidade) {
    const img = await decodificar(b);
    const canvas = document.createElement("canvas");
    canvas.width = d.largura;
    canvas.height = d.altura;
    const ctx = canvas.getContext("2d");
    if (!ctx) {
      img.liberar();
      throw new FotoInvalida("Este navegador não consegue processar a foto (sem canvas 2D).");
    }
    try {
      ctx.drawImage(img.fonte, 0, 0, d.largura, d.altura);
    } finally {
      img.liberar();
    }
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
