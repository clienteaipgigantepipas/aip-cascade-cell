// Capture contract in zod. Same order as Go and Python:
// 1) shape and exact keys (strict objects), 2) normalization and rules.
// Tested against the same fixtures in contracts/fixtures.
//
// Limitation: after JSON.parse, 1e3 and 1000 are the same number, so this
// layer cannot refuse "1e3" the way Go and Python do. The server is the authority.
import { z } from "zod";

import { CATEGORIAS, ESTADOS_PRODUTO, LIMITES, PREFIXO_BLOB, SERVICOS_OS, categoriaPorSlug, type Categoria, type Tipo } from "./catalogo";
import {
  aparar,
  apararEspacos,
  colapsar,
  dataValida,
  normalizarTelefone,
  rotuloValido,
  semControle,
  skuValido,
  tamanho,
  urlBlobValida,
  urlHttpsValida,
  uuidValido,
} from "./texto";

const texto = z.string().nullish();
const inteiro = z.number().int().nullish();

export const dadosOSSchema = z
  .object({
    servico: texto,
    defeito: texto,
    aparelho_modelo: texto,
    cliente_nome: texto,
    cliente_telefone: texto,
    orcamento_centavos: inteiro,
    prazo: texto,
  })
  .strict();

export const capturaBrutaSchema = z
  .object({
    request_id: texto,
    categoria: texto,
    tipo: texto,
    subcategoria: texto,
    sku: texto,
    nome: texto,
    modelo: texto,
    locacao: texto,
    preco_centavos: inteiro,
    quantidade: inteiro,
    estado: texto,
    fotos: z.array(z.string()).nullish(),
    qr_code_url: texto,
    target_url: texto,
    os: dadosOSSchema.nullish(),
  })
  .strict();

export type CapturaBruta = z.infer<typeof capturaBrutaSchema>;

export interface DadosOS {
  servico: string;
  defeito: string;
  aparelho_modelo: string;
  cliente_nome: string;
  cliente_telefone: string;
  orcamento_centavos?: number;
  prazo?: string;
}

/** Normalized, valid capture. Optional fields are absent (never empty strings). */
export interface Captura {
  request_id: string;
  categoria: string;
  tipo: Tipo;
  subcategoria?: string;
  sku: string;
  nome: string;
  modelo?: string;
  locacao: string;
  preco_centavos?: number;
  quantidade?: number;
  estado?: string;
  fotos: string[];
  qr_code_url?: string;
  target_url?: string;
  os?: DadosOS;
}

export interface ErroCampo {
  campo: string;
  codigo: string;
}

/** Rejected capture (HTTP 400, never retried). */
export class ErrosValidacao extends Error {
  constructor(readonly erros: ErroCampo[]) {
    super("captura invalida: " + erros.map((e) => `${e.campo}: ${e.codigo}`).join("; "));
    this.name = "ErrosValidacao";
  }

  get campos(): string[] {
    return this.erros.map((e) => e.campo);
  }
}

export interface Regras {
  /** ALLOWED_BLOB_HOSTS: photo and QR URLs must be on these hosts. */
  hostsBlobPermitidos: readonly string[];
}

export const abaDaCategoria = (slug: string): string | undefined => categoriaPorSlug(slug)?.aba;
export const fotoPrincipal = (c: Pick<Captura, "fotos">): string | undefined => c.fotos[0];

/** Shape and exact keys, with the path of every error. */
export function decodificarCaptura(entrada: unknown): CapturaBruta {
  let dado = entrada;
  if (typeof entrada === "string") {
    try {
      dado = JSON.parse(entrada);
    } catch {
      throw new ErrosValidacao([{ campo: "", codigo: "json_invalido" }]);
    }
  }
  const r = capturaBrutaSchema.safeParse(dado);
  if (r.success) return r.data;

  const erros: ErroCampo[] = [];
  for (const issue of r.error.issues) {
    const base = issue.path.join(".");
    if (issue.code === "unrecognized_keys") {
      for (const k of issue.keys) erros.push({ campo: base ? `${base}.${k}` : k, codigo: "desconhecido" });
    } else if (issue.path.length === 0) {
      erros.push({ campo: "", codigo: "json_invalido" });
    } else {
      erros.push({ campo: base, codigo: "tipo" });
    }
  }
  throw new ErrosValidacao(erros);
}

export function processarCaptura(entrada: unknown, regras: Regras): Captura {
  return normalizarEValidar(decodificarCaptura(entrada), regras);
}

const vazioParaUndefined = (s: string | null | undefined): string | undefined => {
  const v = apararEspacos(s ?? "");
  return v === "" ? undefined : v;
};

type FnErro = (campo: string, codigo: string) => void;

/** Normalizes (NFC, spaces, lowercase request_id, phone digits) and applies the rules. */
export function normalizarEValidar(c: CapturaBruta, regras: Regras): Captura {
  const erros: ErroCampo[] = [];
  const erro: FnErro = (campo, codigo) => erros.push({ campo, codigo });
  const hosts = regras.hostsBlobPermitidos;

  const rid = c.request_id ?? "";
  if (!uuidValido(rid)) erro("request_id", rid ? "invalido" : "obrigatorio");

  const cat = categoriaPorSlug(c.categoria);
  if (!cat) erro("categoria", c.categoria ? "invalido" : "obrigatorio");
  const tipo = c.tipo ?? "";
  if (tipo !== "PRODUTO" && tipo !== "OS") erro("tipo", tipo ? "invalido" : "obrigatorio");
  else if (cat && tipo !== cat.tipo) erro("tipo", "invalido");

  const sku = colapsar(c.sku ?? "");
  if (!sku) erro("sku", "obrigatorio");
  else if (tamanho(sku) > LIMITES.skuMax) erro("sku", "tamanho");
  else if (!skuValido(sku)) erro("sku", "invalido");

  const nome = colapsar(c.nome ?? "");
  validarNome(erro, "nome", nome);

  const modelo = colapsar(c.modelo ?? "") || undefined;
  if (modelo) validarRotulo(erro, "modelo", modelo, LIMITES.modeloMax);

  const locacao = colapsar(c.locacao ?? "");
  if (!locacao) erro("locacao", "obrigatorio");
  else validarRotulo(erro, "locacao", locacao, LIMITES.locacaoMax);

  // OS: the service price usually does not exist at intake (only the quote), so it is optional
  validarCentavos(erro, "preco_centavos", c.preco_centavos, cat?.tipo !== "OS");

  const fotos = c.fotos ?? [];
  if (fotos.length < LIMITES.fotosMin) erro("fotos", "obrigatorio");
  else if (fotos.length > LIMITES.fotosMax) erro("fotos", "tamanho");
  else {
    const vistas = new Set<string>();
    fotos.forEach((f, i) => {
      if (!urlBlobValida(f, LIMITES.urlMax, PREFIXO_BLOB, hosts)) erro(`fotos.${i}`, "nao_permitido");
      else if (vistas.has(f)) erro(`fotos.${i}`, "duplicado");
      vistas.add(f);
    });
  }

  const qr = vazioParaUndefined(c.qr_code_url);
  if (qr && !urlBlobValida(qr, LIMITES.urlMax, PREFIXO_BLOB, hosts)) erro("qr_code_url", "nao_permitido");
  const alvo = vazioParaUndefined(c.target_url);
  if (alvo && !urlHttpsValida(alvo, LIMITES.urlMax, null)) erro("target_url", "invalido");

  const subcategoria = colapsar(c.subcategoria ?? "") || undefined;
  const estado = vazioParaUndefined(c.estado);

  let os: DadosOS | undefined;
  if (cat?.tipo === "OS") os = validarOS(erro, c, subcategoria, estado);
  else if (cat) validarProduto(erro, c, cat, subcategoria, estado);

  if (erros.length > 0) throw new ErrosValidacao(erros);

  const saida: Captura = {
    request_id: rid.toLowerCase(),
    categoria: cat!.slug,
    tipo: cat!.tipo,
    sku,
    nome,
    locacao,
    fotos: [...fotos],
  };
  if (c.preco_centavos != null) saida.preco_centavos = c.preco_centavos;
  if (subcategoria) saida.subcategoria = subcategoria;
  if (modelo) saida.modelo = modelo;
  if (c.quantidade != null) saida.quantidade = c.quantidade;
  if (estado) saida.estado = estado;
  if (qr) saida.qr_code_url = qr;
  if (alvo) saida.target_url = alvo;
  if (os) saida.os = os;
  return saida;
}

function validarNome(erro: FnErro, campo: string, valor: string): void {
  if (!valor) erro(campo, "obrigatorio");
  else if (tamanho(valor) < LIMITES.nomeMin || tamanho(valor) > LIMITES.nomeMax) erro(campo, "tamanho");
  else if (!semControle(valor)) erro(campo, "invalido");
}

function validarRotulo(erro: FnErro, campo: string, valor: string, max: number): void {
  if (tamanho(valor) > max) erro(campo, "tamanho");
  else if (!rotuloValido(valor)) erro(campo, "invalido");
}

function validarCentavos(erro: FnErro, campo: string, valor: number | null | undefined, obrigatorio: boolean): void {
  if (valor == null) {
    if (obrigatorio) erro(campo, "obrigatorio");
    return;
  }
  if (valor < 0 || valor > LIMITES.centavosMax) erro(campo, "invalido");
}

function validarProduto(
  erro: FnErro,
  c: CapturaBruta,
  cat: Categoria,
  subcategoria: string | undefined,
  estado: string | undefined,
): void {
  if (subcategoria && !cat.subcategorias.includes(subcategoria)) erro("subcategoria", "invalido");
  if (c.quantidade == null) erro("quantidade", "obrigatorio");
  else if (c.quantidade < LIMITES.quantidadeMin || c.quantidade > LIMITES.quantidadeMax) erro("quantidade", "invalido");
  if (!estado) erro("estado", "obrigatorio");
  else if (!ESTADOS_PRODUTO.includes(estado)) erro("estado", "invalido");
  if (c.os != null) erro("os", "nao_permitido");
}

function validarOS(
  erro: FnErro,
  c: CapturaBruta,
  subcategoria: string | undefined,
  estado: string | undefined,
): DadosOS | undefined {
  if (subcategoria) erro("subcategoria", "nao_permitido");
  if (c.quantidade != null) erro("quantidade", "nao_permitido");
  if (estado) erro("estado", "nao_permitido");
  const o = c.os;
  if (o == null) {
    erro("os", "obrigatorio");
    return undefined;
  }

  const servico = o.servico ?? "";
  if (!servico) erro("os.servico", "obrigatorio");
  else if (!SERVICOS_OS.some((s) => s.codigo === servico)) erro("os.servico", "invalido");

  const defeito = aparar(o.defeito ?? "");
  if (!defeito) erro("os.defeito", "obrigatorio");
  else if (tamanho(defeito) < LIMITES.defeitoMin || tamanho(defeito) > LIMITES.defeitoMax) erro("os.defeito", "tamanho");
  else if (!semControle(defeito, "\n\t")) erro("os.defeito", "invalido");

  const aparelho = colapsar(o.aparelho_modelo ?? "");
  if (!aparelho) erro("os.aparelho_modelo", "obrigatorio");
  else validarRotulo(erro, "os.aparelho_modelo", aparelho, LIMITES.modeloMax);

  const cliente = colapsar(o.cliente_nome ?? "");
  validarNome(erro, "os.cliente_nome", cliente);

  const telBruto = o.cliente_telefone ?? "";
  let telefone = "";
  if (!apararEspacos(telBruto)) erro("os.cliente_telefone", "obrigatorio");
  else {
    const n = normalizarTelefone(telBruto);
    if (n === null) erro("os.cliente_telefone", "invalido");
    else telefone = n;
  }

  validarCentavos(erro, "os.orcamento_centavos", o.orcamento_centavos, false);

  const prazo = vazioParaUndefined(o.prazo);
  if (prazo && !dataValida(prazo)) erro("os.prazo", "invalido");

  const saida: DadosOS = { servico, defeito, aparelho_modelo: aparelho, cliente_nome: cliente, cliente_telefone: telefone };
  if (o.orcamento_centavos != null) saida.orcamento_centavos = o.orcamento_centavos;
  if (prazo) saida.prazo = prazo;
  return saida;
}

export { CATEGORIAS };
