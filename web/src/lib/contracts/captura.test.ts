import { CATEGORIAS, categoriaPorSlug } from "./catalogo";
import { ErrosValidacao, abaDaCategoria, decodificarCaptura, fotoPrincipal, processarCaptura } from "./captura";
import { dataValida, hostPermitido, normalizarTelefone, urlBlobValida, urlHttpsValida } from "./texto";
import { PREFIXO_BLOB } from "./catalogo";

const regras = { hostsBlobPermitidos: ["fotos.aipcell.test"] };
const produto = {
  request_id: "3f1c9a52-7b4e-4c1d-9a8e-2b6f0d4e8a11",
  categoria: "fones",
  tipo: "PRODUTO",
  sku: "FON-BT-001",
  nome: "Fone TWS",
  locacao: "Prateleira A2 (Fones)",
  preco_centavos: 3990,
  quantidade: 2,
  estado: "NOVO",
  fotos: ["https://fotos.aipcell.test/captures/a.jpg"],
};

function capturarErro(fn: () => unknown): ErrosValidacao {
  try {
    fn();
  } catch (e) {
    if (e instanceof ErrosValidacao) return e;
    throw e;
  }
  throw new Error("deveria ter lancado ErrosValidacao");
}

describe("catalogo", () => {
  it("tem as 7 categorias na ordem das abas", () => {
    // Arrange
    const esperadas = [
      "Fones de Ouvido", "Carregadores & Fontes", "Carregadores Wireless", "Capas & Proteção",
      "Adaptadores & Conectividade", "Acessórios Gerais", "Assistência Técnica (OS Básica)",
    ];

    // Act
    const abas = CATEGORIAS.map((c) => c.aba);

    // Assert
    expect(abas).toEqual(esperadas);
  });

  it("so assistencia_tecnica e OS", () => {
    // Arrange / Act
    const os = CATEGORIAS.filter((c) => c.tipo === "OS").map((c) => c.slug);

    // Assert
    expect(os).toEqual(["assistencia_tecnica"]);
  });

  it("categoriaPorSlug e abaDaCategoria", () => {
    // Arrange / Act / Assert
    expect(categoriaPorSlug("adaptadores")?.aba).toBe("Adaptadores & Conectividade");
    expect(categoriaPorSlug(null)).toBeUndefined();
    expect(abaDaCategoria("fones")).toBe("Fones de Ouvido");
    expect(abaDaCategoria("baterias")).toBeUndefined();
  });
});

describe("processarCaptura", () => {
  it("aceita objeto ja parseado e expoe a foto principal", () => {
    // Arrange
    const entrada = { ...produto };

    // Act
    const c = processarCaptura(entrada, regras);

    // Assert
    expect(fotoPrincipal(c)).toBe("https://fotos.aipcell.test/captures/a.jpg");
    expect(c.quantidade).toBe(2);
  });

  it.each(["{", "[]", "null", '"texto"'])("JSON %s vira erro de raiz", (payload) => {
    // Arrange / Act
    const erro = capturarErro(() => processarCaptura(payload, regras));

    // Assert
    expect(erro.erros[0]?.codigo).toBe("json_invalido");
  });

  it("sem hosts configurados toda foto e recusada", () => {
    // Arrange / Act
    const erro = capturarErro(() => processarCaptura(produto, { hostsBlobPermitidos: [] }));

    // Assert
    expect(erro.campos).toEqual(["fotos.0"]);
  });

  it("mensagem lista os campos", () => {
    // Arrange
    const erro = new ErrosValidacao([{ campo: "sku", codigo: "obrigatorio" }, { campo: "fotos.0", codigo: "nao_permitido" }]);

    // Act / Assert
    expect(erro.message).toBe("captura invalida: sku: obrigatorio; fotos.0: nao_permitido");
    expect(erro.name).toBe("ErrosValidacao");
  });

  it("campo desconhecido dentro de os aponta o caminho completo", () => {
    // Arrange
    const entrada = { ...produto, os: { servico: "TROCA_TELA", imei: "1" } };

    // Act
    const erro = capturarErro(() => decodificarCaptura(entrada));

    // Assert
    expect(erro.campos).toContain("os.imei");
  });
});

describe("regras de texto", () => {
  it.each([
    ["fotos.aipcell.test", ["FOTOS.aipcell.test"], true],
    ["a.blob.upstash.io", ["*.blob.upstash.io"], true],
    ["blob.upstash.io", ["*.blob.upstash.io"], false],
    ["evilblob.upstash.io", ["*.blob.upstash.io"], false],
    ["qualquer.com", [" ", ""], false],
  ] as const)("hostPermitido(%s, %j) = %s", (host, hosts, ok) => {
    // Arrange / Act / Assert
    expect(hostPermitido(host, hosts)).toBe(ok);
  });

  it("urlHttpsValida sem allowlist aceita qualquer host https", () => {
    // Arrange / Act / Assert
    expect(urlHttpsValida("https://loja.exemplo.com.br/item?x=1", 512, null)).toBe(true);
    expect(urlHttpsValida("https://" + "a".repeat(600) + ".com", 512, null)).toBe(false);
  });

  it.each([
    ["2028-02-29", true],
    ["2027-02-29", false],
    ["0099-12-31", true],
    ["2027-13-01", false],
  ])("dataValida(%s) = %s", (data, ok) => {
    // Arrange / Act / Assert
    expect(dataValida(data)).toBe(ok);
  });

  it.each([
    ["5511987654321", "11987654321"],
    ["11 3333 4444", "1133334444"],
    ["119876543210", null],
  ])("normalizarTelefone(%s) = %s", (tel, esperado) => {
    // Arrange / Act / Assert
    expect(normalizarTelefone(tel)).toBe(esperado);
  });
});

describe("urlBlobValida", () => {
  const hosts = ["fotos.aipcell.test"];

  it("usa o prefixo do contrato", () => {
    // Arrange / Act / Assert
    expect(PREFIXO_BLOB).toBe("/captures/");
  });

  it("aceita arquivo dentro do prefixo e recusa sem allowlist", () => {
    // Arrange
    const url = "https://fotos.aipcell.test/captures/x/a.jpg";
    // Act
    const comHosts = urlBlobValida(url, 512, PREFIXO_BLOB, hosts);
    const semHosts = urlBlobValida(url, 512, PREFIXO_BLOB, null);
    // Assert
    expect(comHosts).toBe(true);
    expect(semHosts).toBe(false);
  });

  it.each([
    "https://fotos.aipcell.test",
    "https://fotos.aipcell.test/captures/",
    "https://fotos.aipcell.test/captures/a/",
    "https://fotos.aipcell.test/captures/./a.jpg",
    "https://fotos.aipcell.test/captures/a.jpg?x",
  ])("recusa %s", (url) => {
    // Arrange / Act
    const ok = urlBlobValida(url, 512, PREFIXO_BLOB, hosts);
    // Assert
    expect(ok).toBe(false);
  });
});
