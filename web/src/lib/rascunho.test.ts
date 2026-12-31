import { describe, expect, it } from "vitest";

import { celulaSegura, filaParaCSV, filaParaJSON, utf8Valido } from "./exportar";
import type { ItemFila } from "./fila/db";
import {
  errosPorCampo,
  formatarCentavos,
  mensagemErro,
  montarPayload,
  normalizado,
  paraCentavos,
  rascunhoVazio,
  tipoDoRascunho,
  validarRascunho,
  type Rascunho,
} from "./rascunho";

const produto = (alt: Partial<Rascunho> = {}): Rascunho => ({
  ...rascunhoVazio("fones"),
  sku: "FON-001",
  nome: "Fone TWS Pro",
  locacao: "Prateleira A2 (Fones)",
  precoCentavos: 3990,
  modelo: "iPhone 13 / Tela",
  subcategoria: "TWS",
  ...alt,
});

const os = (): Rascunho => ({
  ...rascunhoVazio("assistencia_tecnica"),
  sku: "OS-0042",
  nome: "Troca de tela",
  locacao: "Bancada 1 / Gaveta 3",
  precoCentavos: 45000,
  os: {
    servico: "TROCA_TELA",
    defeito: "Tela trincada",
    aparelhoModelo: "iPhone 13 / Tela",
    clienteNome: "José da Silva",
    clienteTelefone: "(11) 98765-4321",
    orcamentoCentavos: 40000,
    prazo: "2027-01-10",
  },
});

describe("paraCentavos", () => {
  it.each([
    ["39,90", 3990],
    ["R$ 1.234,56", 123456],
    ["1234.5", 123450],
    ["12", 1200],
    ["1.234", 123400],
    ["0,5", 50],
    ["  R$\u00a07,00 ", 700],
    ["10.", 1000],
    ["12,", 1200],
  ])("%s -> %i", (e, c) => expect(paraCentavos(e)).toBe(c));

  it.each(["", "abc", "1,2,3", "1,234", "12.345,6.7", "-5", "1.23.4", "99999999999999999999"])("%j é inválido ou vazio", (e) => {
    expect(paraCentavos(e)).toBeNull();
  });

  it("formata como a planilha", () => {
    expect(formatarCentavos(123456)).toBe("R$ 1.234,56");
    expect(formatarCentavos(5)).toBe("R$ 0,05");
    expect(formatarCentavos(-100)).toBe("-R$ 1,00");
  });
});

describe("montarPayload e validação", () => {
  it("produto: chaves do contrato, sem OS, target_url = 1ª foto", () => {
    // Arrange
    const fotos = ["https://x.test/captures/a/foto-1.jpg"];
    // Act
    const p = montarPayload(produto(), { requestId: "r1", fotos, qrCodeUrl: "https://x.test/captures/a/qrcode.png" });
    // Assert
    expect(p).toMatchObject({ tipo: "PRODUTO", quantidade: 1, estado: "NOVO", subcategoria: "TWS", target_url: fotos[0], qr_code_url: "https://x.test/captures/a/qrcode.png" });
    expect(p).not.toHaveProperty("os");
    expect(montarPayload(produto({ modelo: " ", subcategoria: "" }), { requestId: "r", fotos: [] })).not.toHaveProperty("modelo");
  });

  it("OS: bloco os, sem quantidade/estado; opcionais vazios saem", () => {
    // Arrange
    const r = os();
    // Act
    const p = montarPayload(r, { requestId: "r1", fotos: ["https://x.test/captures/a/f.jpg"] });
    const semOpcionais = montarPayload({ ...r, os: { ...r.os, orcamentoCentavos: null, prazo: "" } }, { requestId: "r", fotos: [] });
    // Assert
    expect(p.os).toMatchObject({ servico: "TROCA_TELA", cliente_telefone: "(11) 98765-4321", orcamento_centavos: 40000, prazo: "2027-01-10" });
    expect(p).not.toHaveProperty("quantidade");
    expect(semOpcionais.os).not.toHaveProperty("prazo");
    expect(semOpcionais.os).not.toHaveProperty("orcamento_centavos");
    expect(tipoDoRascunho(r)).toBe("OS");
  });

  it("aceita texto real em locação e modelo (anti-falsa-rejeição)", () => {
    for (const v of ["Prateleira A2 (Fones)", "iPhone 13 / Tela", "Vitrine Ç & Ã", "Bancada-1 / Gaveta 3º"]) {
      expect(validarRascunho(produto({ locacao: v, modelo: v }), 1)).toEqual([]);
    }
    expect(validarRascunho(os(), 2)).toEqual([]);
  });

  it("aponta os campos que a API recusaria e a falta de foto", () => {
    // Arrange
    const r = produto({ sku: "", nome: "x", precoCentavos: null, quantidade: 0, subcategoria: "Bluetooth 9" });
    // Act
    const erros = validarRascunho(r, 0);
    // Assert
    expect(errosPorCampo(erros)).toMatchObject({ sku: "Obrigatório", nome: "Tamanho fora do limite", preco_centavos: "Obrigatório", quantidade: "Valor inválido", subcategoria: "Valor inválido", fotos: "Obrigatório" });
    expect(validarRascunho(produto(), 4)).toEqual([{ campo: "fotos", codigo: "tamanho" }]);
    const semCliente = os();
    semCliente.os.clienteTelefone = "123";
    expect(errosPorCampo(validarRascunho(semCliente, 1))["os.cliente_telefone"]).toBe("Valor inválido");
  });

  it("normalizado devolve a captura do contrato", () => {
    const c = normalizado(produto({ nome: "  Fone   TWS  " }), { requestId: "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", fotos: ["https://x.test/captures/a/f.jpg"] }, ["x.test"]);
    expect(c.nome).toBe("Fone TWS");
    expect(c.request_id).toBe("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa");
  });

  it("mensagens", () => {
    expect(mensagemErro("duplicado")).toBe("Repetido");
    expect(mensagemErro("???")).toBe("Valor inválido");
    expect(errosPorCampo([{ campo: "a", codigo: "tipo" }, { campo: "a", codigo: "obrigatorio" }])).toEqual({ a: "Formato inválido" });
  });
});

const item = (alt: Partial<ItemFila["rascunho"]> = {}): ItemFila => ({
  id: "i1",
  requestId: "r1",
  criadoEm: Date.UTC(2026, 11, 29, 12),
  rascunho: produto(alt),
  fotos: [],
  status: "REJECTED",
  tentativas: 2,
  proximaTentativaEm: 0,
  fotosEnviadas: [],
  ultimoErro: 'erro; com "aspas"\nquebra',
});

describe("exportar", () => {
  it.each(["=SOMA(A1)", "+1", "-2", "@x", "\tx", "\rx", "|x", "%x"])("neutraliza %j", (v) => {
    expect(celulaSegura(v).startsWith("'")).toBe(true);
  });

  it("CSV com BOM, ponto e vírgula, CRLF, aspas escapadas e injeção neutralizada", () => {
    // Arrange
    const i = item({ nome: "=HYPERLINK(\"http://x\")", sku: "FON-1" });
    // Act
    const csv = filaParaCSV([i]);
    // Assert
    expect(csv.startsWith("\uFEFFrequest_id;status;aba")).toBe(true);
    expect(csv).toContain("\r\n");
    expect(csv).toContain(`"'=HYPERLINK(""http://x"")"`);
    expect(csv).toContain("Fones de Ouvido");
    expect(csv).toContain("R$ 39,90");
    expect(csv).toContain('"erro; com ""aspas""\nquebra"');
  });

  it("UTF-8 válido: acentos intactos, surrogate solto vira U+FFFD", () => {
    expect(utf8Valido("Película 😀")).toBe("Película 😀");
    expect(utf8Valido("a\uD800b\uDC00")).toBe("a\uFFFDb\uFFFD");
    const bytes = new TextEncoder().encode(filaParaCSV([item({ nome: "Capa \uD83D" })]));
    expect(new TextDecoder("utf-8", { fatal: true }).decode(bytes)).toContain("Capa \uFFFD");
  });

  it("JSON sem fotos, com campos neutralizados e números como números", () => {
    // Arrange + Act
    const j = JSON.parse(filaParaJSON([item({ nome: "@cmd", precoCentavos: null })])) as { itens: Record<string, unknown>[] };
    // Assert
    expect(j.itens[0]).toMatchObject({ nome: "'@cmd", tentativas: 2, preco: "" });
    expect(j.itens[0]).not.toHaveProperty("fotos");
  });

  it("categoria desconhecida exporta o slug", () => {
    expect(filaParaCSV([{ ...item(), rascunho: { ...produto(), categoria: "x" } }])).toContain(";x;");
  });
});
