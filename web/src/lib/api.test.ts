import { describe, expect, it, vi } from "vitest";

import { json, rotear } from "@/test/util";

import { buscarHistorico, desativarConfigGoogle, lerConfigGoogle, salvarConfigGoogle, tokenDeDesenvolvimento, verificarToken } from "./api";

const resumo = { id: "c1", request_id: "r", categoria: "fones", tipo: "PRODUTO", sku: "S", nome: "N", locacao: "L", preco_centavos: 10, status: "SYNCED", sincronizacao: "PROCESSED", tentativas: 1, foto_principal_url: "f", created_at: "2026-12-29T12:00:00Z" };

describe("api", () => {
  it("histórico com filtros e cursor", async () => {
    // Arrange
    const chamadas = rotear({ "GET /api/v1/capturas": () => json({ capturas: [resumo], proximo: "2026-12-29T12:00:00Z" }) });
    // Act
    const p = await buscarHistorico("tok", { categoria: "fones", antes: "x", limite: 20 });
    const semFiltro = await buscarHistorico("tok");
    // Assert
    expect(chamadas[0]!.url).toBe("/api/v1/capturas?categoria=fones&antes=x&limite=20");
    expect(chamadas[1]!.url).toBe("/api/v1/capturas");
    expect(p).toEqual({ capturas: [resumo], proximo: "2026-12-29T12:00:00Z" });
    expect(semFiltro.capturas).toHaveLength(1);
  });

  it("histórico: sem cursor, resposta inválida e 401", async () => {
    rotear({ "GET /api/v1/capturas": () => json({ capturas: [], proximo: "" }) });
    expect(await buscarHistorico("t")).toEqual({ capturas: [] });
    rotear({ "GET /api/v1/capturas": () => json({ capturas: [{ id: 1 }] }) });
    await expect(buscarHistorico("t")).rejects.toThrow("inválida");
    rotear({ "GET /api/v1/capturas": () => json({}, 401) });
    await expect(buscarHistorico("t")).rejects.toMatchObject({ status: 401 });
  });

  it("verificarToken: 401, 403, ok e offline", async () => {
    rotear({ "GET /api/v1/abas": () => json({}, 401) });
    expect(await verificarToken("t")).toContain("JWT_SECRET diferente");
    rotear({ "GET /api/v1/abas": () => json({}, 403) });
    expect(await verificarToken("t")).toContain("permissão");
    rotear({ "GET /api/v1/abas": () => json({}, 404) });
    expect(await verificarToken("t")).toContain("API_PROXY_TARGET");
    rotear({ "GET /api/v1/abas": () => json({ abas: [] }) });
    expect(await verificarToken("t")).toBeNull();
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("offline")));
    expect(await verificarToken("t")).toBeNull();
  });

  it("config do Google: ler, salvar, desligar e erro", async () => {
    // Arrange
    const chamadas = rotear({
      "GET /api/v1/google-spreadsheet-config": () => json({ habilitado: true, spreadsheet_id: "abc" }),
      "PUT /api/v1/google-spreadsheet-config": () => json({ habilitado: true, spreadsheet_id: "novo" }),
      "DELETE /api/v1/google-spreadsheet-config": () => new Response(null, { status: 204 }),
    });
    // Act + Assert
    expect(await lerConfigGoogle("t")).toEqual({ habilitado: true, spreadsheet_id: "abc" });
    expect(await salvarConfigGoogle("t", "novo", "{}")).toMatchObject({ spreadsheet_id: "novo" });
    expect(JSON.parse(chamadas[1]!.init.body as string)).toEqual({ spreadsheet_id: "novo", service_account_json: "{}" });
    await desativarConfigGoogle("t");
    expect(chamadas[2]!.metodo).toBe("DELETE");
    rotear({
      "GET /api/v1/google-spreadsheet-config": () => json({}, 403),
      "PUT /api/v1/google-spreadsheet-config": () => json({ detail: "compartilhe a planilha" }, 400),
      "DELETE /api/v1/google-spreadsheet-config": () => json({}, 500),
    });
    await expect(lerConfigGoogle("t")).rejects.toMatchObject({ status: 403 });
    await expect(salvarConfigGoogle("t", "x", "{}")).rejects.toThrow("compartilhe");
    await expect(desativarConfigGoogle("t")).rejects.toMatchObject({ status: 500 });
  });

  it("token de desenvolvimento", async () => {
    rotear({ "GET /api/v1/dev/token": () => json({ token: "abc" }) });
    expect(await tokenDeDesenvolvimento()).toBe("abc");
    rotear({ "GET /api/v1/dev/token": () => json({ token: "" }) });
    expect(await tokenDeDesenvolvimento()).toBeNull();
    rotear({ "GET /api/v1/dev/token": () => json({}, 404) });
    expect(await tokenDeDesenvolvimento()).toBeNull();
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("x")));
    expect(await tokenDeDesenvolvimento()).toBeNull();
  });
});
