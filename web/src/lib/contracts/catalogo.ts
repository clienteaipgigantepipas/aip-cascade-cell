// Same contracts/categorias.json that Go and Python read.
import catalogoJSON from "../../../../contracts/categorias.json";

export type Tipo = "PRODUTO" | "OS";

export interface Categoria {
  slug: string;
  aba: string;
  tipo: Tipo;
  ordem: number;
  subcategorias: string[];
}

interface CatalogoBruto {
  versao: number;
  categorias: Array<Omit<Categoria, "tipo"> & { tipo: string }>;
  servicos_os: Array<{ codigo: string; nome: string }>;
  estados_produto: string[];
  prefixo_blob: string;
  limites: Record<string, number>;
}

const bruto = catalogoJSON as CatalogoBruto;

function paraTipo(t: string): Tipo {
  if (t !== "PRODUTO" && t !== "OS") throw new Error(`tipo invalido no catalogo: ${t}`);
  return t;
}

export const CATEGORIAS: readonly Categoria[] = [...bruto.categorias]
  .sort((a, b) => a.ordem - b.ordem)
  .map((c) => ({ ...c, tipo: paraTipo(c.tipo) }));

export const SERVICOS_OS: readonly { codigo: string; nome: string }[] = bruto.servicos_os;
if (!/^\/.+\/$/.test(bruto.prefixo_blob)) throw new Error(`prefixo_blob invalido: ${bruto.prefixo_blob}`);
export const PREFIXO_BLOB: string = bruto.prefixo_blob;
export const ESTADOS_PRODUTO: readonly string[] = bruto.estados_produto;

function limite(nome: string): number {
  const v = bruto.limites[nome];
  if (v === undefined) throw new Error(`limite ausente no catalogo: ${nome}`);
  return v;
}

export const LIMITES = {
  skuMax: limite("sku_max"),
  nomeMin: limite("nome_min"),
  nomeMax: limite("nome_max"),
  modeloMax: limite("modelo_max"),
  locacaoMax: limite("locacao_max"),
  defeitoMin: limite("defeito_min"),
  defeitoMax: limite("defeito_max"),
  urlMax: limite("url_max"),
  fotosMin: limite("fotos_min"),
  fotosMax: limite("fotos_max"),
  quantidadeMin: limite("quantidade_min"),
  quantidadeMax: limite("quantidade_max"),
  centavosMax: limite("centavos_max"),
} as const;

export function categoriaPorSlug(slug: string | null | undefined): Categoria | undefined {
  return CATEGORIAS.find((c) => c.slug === slug);
}
