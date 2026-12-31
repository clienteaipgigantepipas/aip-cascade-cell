import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { Codificador } from "@/lib/imagem";
import type { Rascunho } from "@/lib/rascunho";
import { arquivoJpeg } from "@/test/util";

import CampoFotos from "./CampoFotos";
import CapturaForm, { sugerirSku } from "./CapturaForm";
import SeletorCategoria from "./SeletorCategoria";

const cod: Codificador = { medir: async () => ({ largura: 100, altura: 100 }), reduzir: async (b) => b };

function montar(categoria = "fones", aoSalvar = vi.fn(async (_r: Rascunho, _f: Blob[]) => undefined)) {
  const u = userEvent.setup();
  const r = render(<CapturaForm categoria={categoria} aoSalvar={aoSalvar} codificador={cod} />);
  return { u, aoSalvar, ...r };
}

async function fotografar(n = 1) {
  const input = screen.getByLabelText("Tirar foto com a câmera");
  fireEvent.change(input, { target: { files: Array.from({ length: n }, (_, i) => arquivoJpeg(`f${i}.jpg`)) } });
  await screen.findAllByAltText(/Foto \d/);
}

describe("CapturaForm (produto)", () => {
  it("salva com texto real de locação e modelo e limpa mantendo a locação", async () => {
    // Arrange
    const { u, aoSalvar } = montar();
    await fotografar();
    await u.type(screen.getByLabelText("Nome do produto"), "Fone TWS Pro");
    await u.click(screen.getByRole("radio", { name: "TWS" }));
    await u.type(screen.getByLabelText("SKU / código"), "FON-001");
    await u.type(screen.getByLabelText("Modelo compatível"), "iPhone 13 / Tela");
    await u.click(screen.getByRole("radio", { name: "Seminovo" }));
    await u.click(screen.getByRole("button", { name: "Aumentar quantidade" }));
    await u.type(screen.getByLabelText("Preço de venda"), "R$ 39,90");
    await u.type(screen.getByLabelText("Locação"), "Prateleira A2 (Fones)");
    // Act
    await u.click(screen.getByRole("button", { name: "Salvar e gerar QR" }));
    // Assert
    await waitFor(() => expect(aoSalvar).toHaveBeenCalledTimes(1));
    const [r, fotos] = aoSalvar.mock.calls[0]!;
    expect(r).toMatchObject({ nome: "Fone TWS Pro", sku: "FON-001", subcategoria: "TWS", estado: "SEMINOVO", quantidade: 2, precoCentavos: 3990, modelo: "iPhone 13 / Tela", locacao: "Prateleira A2 (Fones)" });
    expect(fotos).toHaveLength(1);
    await waitFor(() => expect(screen.getByLabelText("Nome do produto")).toHaveValue(""));
    expect(screen.getByLabelText("Locação")).toHaveValue("Prateleira A2 (Fones)");
    expect(screen.queryByAltText("Foto 1")).not.toBeInTheDocument();
  });

  it("mostra os erros do contrato, foca o primeiro e não salva", async () => {
    // Arrange
    const { u, aoSalvar } = montar();
    await u.type(screen.getByLabelText("Preço de venda"), "abc");
    // Act
    await u.click(screen.getByRole("button", { name: "Salvar e gerar QR" }));
    // Assert
    expect(aoSalvar).not.toHaveBeenCalled();
    const nome = screen.getByLabelText("Nome do produto");
    expect(nome).toHaveAttribute("aria-invalid", "true");
    expect(nome).toHaveFocus();
    expect(screen.getAllByText("Obrigatório").length).toBeGreaterThan(2);
    expect(screen.getByLabelText("Preço de venda")).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("Obrigatório");
  });

  it("Ctrl+Enter salva; falha ao guardar aparece", async () => {
    // Arrange
    const aoSalvar = vi.fn().mockRejectedValue(new Error("IndexedDB cheio"));
    const { u } = montar("fones", aoSalvar);
    await fotografar();
    await u.type(screen.getByLabelText("Nome do produto"), "Fone");
    await u.click(screen.getByRole("button", { name: "Gerar" }));
    await u.type(screen.getByLabelText("Preço de venda"), "10");
    await u.type(screen.getByLabelText("Locação"), "A1");
    // Act
    await u.keyboard("{Control>}{Enter}{/Control}");
    // Assert
    await screen.findByText("IndexedDB cheio");
    expect(aoSalvar).toHaveBeenCalledTimes(1);
    expect((screen.getByLabelText("SKU / código") as HTMLInputElement).value).toMatch(/^FON-[0-9A-Z]{1,6}$/);
  });

  it("quantidade: digitação e limites do stepper", async () => {
    const { u } = montar();
    const q = screen.getByLabelText("Quantidade");
    await u.click(screen.getByRole("button", { name: "Diminuir quantidade" }));
    expect(q).toHaveValue("1");
    await u.clear(q);
    expect(q).toHaveValue("");
    await u.type(q, "4x2");
    expect(q).toHaveValue("42");
    await u.click(screen.getByRole("radio", { name: "Novo" }));
    expect(screen.getByRole("radio", { name: "Novo" })).toHaveAttribute("aria-checked", "false");
  });

  it("trocar de categoria limpa o rascunho mas mantém a locação", async () => {
    // Arrange
    const { u, rerender, aoSalvar } = montar();
    await u.type(screen.getByLabelText("Nome do produto"), "Capa");
    await u.type(screen.getByLabelText("Locação"), "Vitrine 2");
    // Act
    rerender(<CapturaForm categoria="capas_protecao" aoSalvar={aoSalvar} codificador={cod} />);
    // Assert
    await waitFor(() => expect(screen.getByLabelText("Nome do produto")).toHaveValue(""));
    expect(screen.getByLabelText("Locação")).toHaveValue("Vitrine 2");
    expect(screen.getByRole("radio", { name: "Película 3D" })).toBeInTheDocument();
  });
});

describe("CapturaForm (OS)", () => {
  it("salva a OS; descrição vazia vira serviço + aparelho", async () => {
    // Arrange
    const { u, aoSalvar } = montar("assistencia_tecnica");
    await fotografar(2);
    await u.click(screen.getByRole("radio", { name: "Troca de tela" }));
    await u.type(screen.getByLabelText("Aparelho"), "iPhone 13 / Tela");
    await u.type(screen.getByLabelText("Nº da OS"), "OS-0042");
    await u.type(screen.getByLabelText("Defeito relatado"), "Tela trincada no canto");
    await u.type(screen.getByLabelText("Cliente"), "José da Silva");
    await u.type(screen.getByLabelText("Telefone do cliente"), "(11) 98765-4321");
    await u.type(screen.getByLabelText("Orçamento"), "380");
    fireEvent.change(screen.getByLabelText("Prazo de entrega"), { target: { value: "2027-01-10" } });
    await u.type(screen.getByLabelText("Valor do serviço"), "450,00");
    await u.type(screen.getByLabelText("Onde fica o aparelho"), "Bancada 1 / Gaveta 3");
    // Act
    await u.click(screen.getByRole("button", { name: "Salvar e gerar QR" }));
    // Assert
    await waitFor(() => expect(aoSalvar).toHaveBeenCalled());
    const [r, fotos] = aoSalvar.mock.calls[0]!;
    expect(r.nome).toBe("Troca de tela iPhone 13 / Tela");
    expect(r.os).toMatchObject({ servico: "TROCA_TELA", orcamentoCentavos: 38000, prazo: "2027-01-10", clienteTelefone: "(11) 98765-4321" });
    expect(r.precoCentavos).toBe(45000);
    expect(fotos).toHaveLength(2);
  });

  it("OS sem serviço e com orçamento inválido não salva", async () => {
    const { u, aoSalvar } = montar("assistencia_tecnica");
    await u.type(screen.getByLabelText("Orçamento"), "xx");
    await u.click(screen.getByRole("button", { name: "Gerar" }));
    await u.click(screen.getByRole("button", { name: "Salvar e gerar QR" }));
    expect(aoSalvar).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Orçamento")).toHaveAttribute("aria-invalid", "true");
    expect((screen.getByLabelText("Nº da OS") as HTMLInputElement).value).toMatch(/^OS-/);
  });
});

describe("CampoFotos", () => {
  it("até 3 fotos, a 1ª marcada como QR; remove; recusa o que não é imagem", async () => {
    // Arrange
    const u = userEvent.setup();
    let fotos: Blob[] = [];
    const { rerender } = render(<CampoFotos fotos={fotos} aoMudar={(f) => (fotos = f)} codificador={cod} />);
    // Act
    fireEvent.change(screen.getByLabelText("Escolher foto do computador"), { target: { files: [arquivoJpeg(), arquivoJpeg(), arquivoJpeg(), arquivoJpeg()] } });
    await waitFor(() => expect(fotos).toHaveLength(3));
    rerender(<CampoFotos fotos={fotos} aoMudar={(f) => (fotos = f)} codificador={cod} />);
    // Assert
    expect(await screen.findAllByAltText(/Foto \d/)).toHaveLength(3);
    expect(within(screen.getByAltText("Foto 1").parentElement!).getByText("QR")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Fotografar" })).not.toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Remover foto 2" }));
    expect(fotos).toHaveLength(2);
    rerender(<CampoFotos fotos={[]} aoMudar={(f) => (fotos = f)} codificador={cod} />);
    fireEvent.change(screen.getByLabelText("Tirar foto com a câmera"), { target: { files: [new File(["GIF89a"], "a.gif", { type: "image/gif" })] } });
    expect(await screen.findByRole("alert")).toHaveTextContent("JPEG ou PNG");
  });

  it("arrastar e soltar no desktop; erro inesperado e lista vazia", async () => {
    // Arrange
    const aoMudar = vi.fn();
    render(<CampoFotos fotos={[]} aoMudar={aoMudar} codificador={cod} erro="Obrigatório" />);
    const area = screen.getByTestId("area-soltar");
    // Act
    fireEvent.dragOver(area);
    fireEvent.dragLeave(area);
    fireEvent.drop(area, { dataTransfer: { files: [arquivoJpeg()] } });
    // Assert
    await waitFor(() => expect(aoMudar).toHaveBeenCalledWith([expect.any(Blob)]));
    expect(screen.getByRole("alert")).toHaveTextContent("Obrigatório");
    fireEvent.change(screen.getByLabelText("Tirar foto com a câmera"), { target: { files: [] } });
    const quebrado: Codificador = { medir: async () => ({ largura: 1, altura: 1 }), reduzir: vi.fn() };
    const ruim = { ...quebrado, medir: vi.fn().mockRejectedValue(new Error("x")) };
    render(<CampoFotos fotos={[]} aoMudar={aoMudar} codificador={{ medir: ruim.medir, reduzir: ruim.reduzir }} idCamera="cam2" />);
    fireEvent.change(document.getElementById("cam2")!, { target: { files: [arquivoJpeg()] } });
    expect(await screen.findByText(/corrompida/)).toBeInTheDocument();
  });

  it("falha que não é FotoInvalida mostra mensagem genérica", async () => {
    const c: Codificador = { medir: async () => ({ largura: 9000, altura: 9000 }), reduzir: vi.fn().mockRejectedValue(new Error("canvas")) };
    render(<CampoFotos fotos={[]} aoMudar={vi.fn()} codificador={c} />);
    fireEvent.change(screen.getByLabelText("Tirar foto com a câmera"), { target: { files: [arquivoJpeg()] } });
    expect(await screen.findByRole("alert")).toHaveTextContent("Não foi possível ler a foto.");
  });
});

describe("SeletorCategoria e SKU", () => {
  it("marca a categoria ativa e avisa a troca", async () => {
    const u = userEvent.setup();
    const aoMudar = vi.fn();
    render(<SeletorCategoria valor="fones" aoMudar={aoMudar} />);
    expect(screen.getByRole("radio", { name: /Fones de Ouvido/ })).toHaveAttribute("aria-checked", "true");
    await u.click(screen.getByRole("radio", { name: /Assistência Técnica/ }));
    expect(aoMudar).toHaveBeenCalledWith("assistencia_tecnica");
    expect(screen.getAllByRole("radio")).toHaveLength(7);
  });

  it("sugerirSku usa o prefixo da categoria", () => {
    expect(sugerirSku("carregadores_wireless", 1_700_000_000_000)).toMatch(/^WIR-[0-9A-Z]{6}$/);
    expect(sugerirSku("x", 35)).toBe("ITM-Z");
  });
});
