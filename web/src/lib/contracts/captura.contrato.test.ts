// zod contract against the fixtures shared with Go and Pydantic.
import validas from "../../../../contracts/fixtures/capturas_validas.json";
import invalidas from "../../../../contracts/fixtures/capturas_invalidas.json";

import { ErrosValidacao, processarCaptura, type Captura } from "./captura";

interface Caso {
  nome: string;
  base: string;
  alterar?: Record<string, unknown>;
  remover?: string[];
  esperado?: Record<string, unknown>;
  campo?: string;
}

const bases = validas.bases as Record<string, Record<string, unknown>>;
const regras = { hostsBlobPermitidos: validas.allowed_blob_hosts };

function navegar(atual: unknown, partes: string[]): unknown {
  for (const p of partes) {
    atual = Array.isArray(atual) ? atual[Number(p)] : (atual as Record<string, unknown>)[p];
  }
  return atual;
}

function montarPayload(caso: Caso): string {
  const dado = structuredClone(bases[caso.base]!);
  for (const [caminho, valor] of Object.entries(caso.alterar ?? {})) {
    const partes = caminho.split(".");
    const pai = navegar(dado, partes.slice(0, -1)) as Record<string, unknown> | unknown[];
    const ultimo = partes[partes.length - 1]!;
    if (Array.isArray(pai)) pai[Number(ultimo)] = valor;
    else pai[ultimo] = valor;
  }
  for (const caminho of caso.remover ?? []) {
    const partes = caminho.split(".");
    const pai = navegar(dado, partes.slice(0, -1)) as Record<string, unknown>;
    delete pai[partes[partes.length - 1]!];
  }
  return JSON.stringify(dado);
}

function valorNormalizado(c: Captura, caminho: string): unknown {
  let atual: unknown = JSON.parse(JSON.stringify(c));
  for (const p of caminho.split(".")) {
    if (Array.isArray(atual)) atual = atual[Number(p)];
    else if (atual && typeof atual === "object") atual = (atual as Record<string, unknown>)[p];
    else return null;
  }
  return atual ?? null;
}

describe("contrato: capturas validas", () => {
  it.each((validas.casos as Caso[]).map((c) => [c.nome, c] as const))("%s", (_nome, caso) => {
    // Arrange
    const payload = montarPayload(caso);

    // Act
    const captura = processarCaptura(payload, regras);

    // Assert
    for (const [caminho, esperado] of Object.entries(caso.esperado ?? {})) {
      expect(valorNormalizado(captura, caminho), caminho).toEqual(esperado);
    }
  });
});

describe("contrato: capturas invalidas", () => {
  it.each((invalidas.casos as Caso[]).map((c) => [c.nome, c] as const))("%s", (_nome, caso) => {
    // Arrange
    const payload = montarPayload(caso);

    // Act
    let erro: unknown;
    try {
      processarCaptura(payload, regras);
    } catch (e) {
      erro = e;
    }

    // Assert
    expect(erro).toBeInstanceOf(ErrosValidacao);
    expect((erro as ErrosValidacao).campos).toContain(caso.campo);
  });
});
