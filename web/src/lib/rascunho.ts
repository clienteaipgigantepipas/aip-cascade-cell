// What the counter form produces, before photos have URLs. Validated with the
// same contract the API uses (placeholder photo URLs), so the form never
// accepts what the server would refuse, nor refuses what it would accept.
import { LIMITES, categoriaPorSlug, type Tipo } from "./contracts/catalogo";
import { ErrosValidacao, normalizarEValidar, type Captura, type ErroCampo } from "./contracts/captura";

export interface RascunhoOS {
  servico: string;
  defeito: string;
  aparelhoModelo: string;
  clienteNome: string;
  clienteTelefone: string;
  orcamentoCentavos: number | null;
  prazo: string; // yyyy-mm-dd or ""
}

export interface Rascunho {
  categoria: string;
  sku: string;
  nome: string;
  locacao: string;
  precoCentavos: number | null;
  subcategoria: string;
  modelo: string;
  quantidade: number | null;
  estado: string;
  os: RascunhoOS;
}

export const OS_VAZIA: RascunhoOS = {
  servico: "",
  defeito: "",
  aparelhoModelo: "",
  clienteNome: "",
  clienteTelefone: "",
  orcamentoCentavos: null,
  prazo: "",
};

export function rascunhoVazio(categoria: string): Rascunho {
  return {
    categoria,
    sku: "",
    nome: "",
    locacao: "",
    precoCentavos: null,
    subcategoria: "",
    modelo: "",
    quantidade: 1,
    estado: "NOVO",
    os: { ...OS_VAZIA },
  };
}

export const tipoDoRascunho = (r: Pick<Rascunho, "categoria">): Tipo | undefined => categoriaPorSlug(r.categoria)?.tipo;

/**
 * "39,90", "R$ 1.234,56", "1234.5", "12" -> cents. null when empty or not money.
 * A comma is the decimal separator; with only dots, a dot followed by 3 digits is thousands.
 */
export function paraCentavos(entrada: string): number | null {
  const s = entrada.replace(/R\$/gi, "").replace(/\s|\u00a0/g, "");
  if (s === "") return null;
  let inteiro: string;
  let decimal = "";
  if (s.includes(",")) {
    const [a, b, ...resto] = s.split(",");
    if (resto.length > 0 || !/^\d{1,3}(\.\d{3})*$|^\d+$/.test(a ?? "")) return null;
    inteiro = (a ?? "").replace(/\./g, "");
    decimal = b ?? "";
  } else if (/^\d{1,3}(\.\d{3})+$/.test(s)) {
    inteiro = s.replace(/\./g, "");
  } else {
    const m = /^(\d+)(?:\.(\d*))?$/.exec(s);
    if (!m) return null;
    inteiro = m[1]!;
    decimal = m[2] ?? "";
  }
  if (!/^\d*$/.test(decimal) || decimal.length > 2 || inteiro === "") return null;
  const valor = Number(inteiro) * 100 + Number(decimal.padEnd(2, "0") || "0");
  return Number.isSafeInteger(valor) ? valor : null;
}

/** 123456 -> "R$ 1.234,56" (same format the worker writes to the sheet). */
export function formatarCentavos(c: number): string {
  const reais = Math.floor(Math.abs(c) / 100)
    .toString()
    .replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  const cent = String(Math.abs(c) % 100).padStart(2, "0");
  return `${c < 0 ? "-" : ""}R$ ${reais},${cent}`;
}

export interface Urls {
  requestId: string;
  fotos: string[];
  qrCodeUrl?: string;
}

/** Capture JSON in the contract shape (exact keys; empty optionals left out). */
export function montarPayload(r: Rascunho, u: Urls): Record<string, unknown> {
  const tipo = tipoDoRascunho(r);
  const p: Record<string, unknown> = {
    request_id: u.requestId,
    categoria: r.categoria,
    tipo,
    sku: r.sku,
    nome: r.nome,
    locacao: r.locacao,
    preco_centavos: r.precoCentavos,
    fotos: u.fotos,
  };
  if (u.qrCodeUrl) p.qr_code_url = u.qrCodeUrl;
  if (u.fotos[0]) p.target_url = u.fotos[0];
  if (r.modelo.trim()) p.modelo = r.modelo;
  if (tipo === "OS") {
    const os: Record<string, unknown> = {
      servico: r.os.servico,
      defeito: r.os.defeito,
      aparelho_modelo: r.os.aparelhoModelo,
      cliente_nome: r.os.clienteNome,
      cliente_telefone: r.os.clienteTelefone,
    };
    if (r.os.orcamentoCentavos !== null) os.orcamento_centavos = r.os.orcamentoCentavos;
    if (r.os.prazo.trim()) os.prazo = r.os.prazo;
    p.os = os;
  } else {
    if (r.subcategoria.trim()) p.subcategoria = r.subcategoria;
    p.quantidade = r.quantidade;
    p.estado = r.estado;
  }
  return p;
}

const HOST_FICTICIO = "fila.invalid";
const ID_FICTICIO = "00000000-0000-4000-8000-000000000000";

/** Errors the API would answer for this draft, plus the photo count. */
export function validarRascunho(r: Rascunho, quantasFotos: number): ErroCampo[] {
  const fotos = Array.from({ length: Math.min(quantasFotos, LIMITES.fotosMax) }, (_, i) => `https://${HOST_FICTICIO}/captures/x/foto-${i + 1}.jpg`);
  const erros: ErroCampo[] = [];
  try {
    normalizarEValidar(montarPayload(r, { requestId: ID_FICTICIO, fotos }) as never, { hostsBlobPermitidos: [HOST_FICTICIO] });
  } catch (e) {
    if (!(e instanceof ErrosValidacao)) throw e;
    erros.push(...e.erros.filter((x) => !x.campo.startsWith("fotos")));
  }
  if (quantasFotos < LIMITES.fotosMin) erros.push({ campo: "fotos", codigo: "obrigatorio" });
  if (quantasFotos > LIMITES.fotosMax) erros.push({ campo: "fotos", codigo: "tamanho" });
  return erros;
}

/** Normalized capture the API will store (used for the preview and the label). */
export function normalizado(r: Rascunho, u: Urls, hosts: readonly string[]): Captura {
  return normalizarEValidar(montarPayload(r, u) as never, { hostsBlobPermitidos: hosts });
}

const MENSAGENS: Record<string, string> = {
  obrigatorio: "Obrigatório",
  tamanho: "Tamanho fora do limite",
  invalido: "Valor inválido",
  tipo: "Formato inválido",
  nao_permitido: "Não permitido aqui",
  duplicado: "Repetido",
  desconhecido: "Campo desconhecido",
};

export const mensagemErro = (codigo: string): string => MENSAGENS[codigo] ?? "Valor inválido";

/** {campo: mensagem}, first error of each field. */
export function errosPorCampo(erros: readonly ErroCampo[]): Record<string, string> {
  const m: Record<string, string> = {};
  for (const e of erros) m[e.campo] ??= mensagemErro(e.codigo);
  return m;
}
