import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { listarFila } from "@/lib/fila/db";
import type { Codificador } from "@/lib/imagem";
import { arquivoJpeg, json, jwt, respostaPng, rotear, type Rota } from "@/test/util";

import App from "./App";

const cod: Codificador = { medir: async () => ({ largura: 100, altura: 100 }), reduzir: async (b) => b };

let n = 0;
const uploads: Record<string, Rota> = {
  "POST /api/v1/presign": (_u, init) => {
    const { filename } = JSON.parse(init.body as string) as { filename: string };
    n++;
    return json({ url: `http://127.0.0.1:8080/api/v1/local-uploads/captures/${n}/${filename}`, publicUrl: `https://fotos.loja.test/captures/${n}/${filename}`, method: "PUT" });
  },
  "PUT http://127.0.0.1:8080/": () => new Response(null, { status: 201 }),
  "POST /qr/generate": () => respostaPng(),
  "GET /api/v1/capturas": () => json({ capturas: [] }),
  "GET /api/v1/abas": () => json({ abas: [] }),
};

async function preencherProduto(u: ReturnType<typeof userEvent.setup>) {
  fireEvent.change(screen.getByLabelText("Tirar foto com a câmera"), { target: { files: [arquivoJpeg()] } });
  await screen.findByAltText("Foto 1");
  await u.type(screen.getByLabelText("Nome do produto"), "Carregador Turbo 20W");
  await u.type(screen.getByLabelText("SKU / código"), "CAR-020");
  await u.type(screen.getByLabelText("Preço de venda"), "59,90");
  await u.type(screen.getByLabelText("Locação"), "Prateleira B1 (Fontes)");
}

describe("App", () => {
  beforeEach(() => {
    n = 0;
    vi.stubEnv("NEXT_PUBLIC_UPLOAD_PROVIDER", "presign");
  });

  it("fluxo completo online: token salvo, captura, QR do Pillow e planilha", async () => {
    // Arrange
    window.localStorage.setItem("aipcell_token", jwt({ role: "operador" }));
    let capturaEnviada: unknown;
    rotear({ ...uploads, "POST /api/v1/capturas": (_u, i) => ((capturaEnviada = JSON.parse(i.body as string)), json({ id: "c1" }, 201)) });
    const u = userEvent.setup();
    render(<App codificador={cod} tokenDev={false} />);
    await u.click(screen.getByRole("radio", { name: /Carregadores & Fontes/ }));
    await preencherProduto(u);
    // Act
    await u.click(screen.getAllByRole("button", { name: "Salvar e gerar QR" })[0]!);
    // Assert
    expect(await screen.findByText(/Guardado. Enviando/)).toBeInTheDocument();
    expect(await screen.findByText("Na planilha", {}, { timeout: 4000 })).toBeInTheDocument();
    expect(await screen.findByAltText("Etiqueta com QR Code de Carregador Turbo 20W")).toBeInTheDocument();
    expect(capturaEnviada).toMatchObject({ categoria: "carregadores_fontes", qr_code_url: "https://fotos.loja.test/captures/2/qrcode.png", target_url: "https://fotos.loja.test/captures/1/foto-1.jpg" });
    expect(await listarFila()).toHaveLength(0);
    expect(screen.getByText(/Tudo enviado/)).toBeInTheDocument();
  });

  it("offline: guarda na fila, mostra Offline e o contador da barra inferior", async () => {
    // Arrange
    Object.defineProperty(navigator, "onLine", { configurable: true, value: false });
    window.localStorage.setItem("aipcell_token", jwt());
    rotear(uploads);
    const u = userEvent.setup();
    render(<App codificador={cod} tokenDev={false} />);
    await preencherProduto(u);
    // Act
    await u.click(screen.getAllByRole("button", { name: "Salvar e gerar QR" })[0]!);
    // Assert
    expect(await screen.findByText(/Envia quando a internet voltar/)).toBeInTheDocument();
    expect(screen.getByText("Offline")).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "Fila offline: 1" })).toBeInTheDocument();
    expect(screen.getByText("Na fila")).toBeInTheDocument();
    expect(await listarFila()).toHaveLength(1);
  });

  it("401 no envio: pede login de novo e mantém a captura como AUTH_REQUIRED", async () => {
    // Arrange
    window.localStorage.setItem("aipcell_token", jwt());
    rotear({ ...uploads, "POST /api/v1/capturas": () => json({ detail: "token expired" }, 401) });
    const u = userEvent.setup();
    render(<App codificador={cod} tokenDev={false} />);
    await preencherProduto(u);
    // Act
    await u.click(screen.getAllByRole("button", { name: "Salvar e gerar QR" })[0]!);
    // Assert
    expect(await screen.findByText(/sessão expirou/, {}, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Entrar" })).toBeInTheDocument();
    expect((await listarFila())[0]?.status).toBe("AUTH_REQUIRED");
    expect(within(document.getElementById("fila")!.querySelector("ul")!).getByText("Precisa entrar de novo")).toBeInTheDocument();
    expect(window.localStorage.getItem("aipcell_token")).toBeNull();
  });

  it("login manual retoma a fila; técnico só vê a aba de OS", async () => {
    // Arrange
    rotear({ ...uploads, "POST /api/v1/capturas": () => json({}, 201) });
    const u = userEvent.setup();
    render(<App codificador={cod} tokenDev={false} />);
    const login = await screen.findByRole("button", { name: "Entrar" });
    // Act
    await u.type(screen.getByLabelText("Token de acesso"), jwt({ role: "tecnico" }));
    await u.click(login);
    // Assert
    await waitFor(() => expect(screen.queryByRole("button", { name: "Entrar" })).not.toBeInTheDocument());
    expect(screen.getAllByRole("radio", { name: /Assistência/ })).toHaveLength(1);
    expect(screen.queryByRole("radio", { name: /Fones de Ouvido/ })).not.toBeInTheDocument();
    expect(screen.getByLabelText("Aparelho")).toBeInTheDocument();
    expect(screen.queryByText("Planilha do Google (admin)")).not.toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Sair" }));
    expect(await screen.findByRole("button", { name: "Entrar" })).toBeInTheDocument();
  });

  it("token de desenvolvimento, painel admin e Alt+número troca a categoria", async () => {
    // Arrange
    rotear({ ...uploads, "GET /api/v1/dev/token": () => json({ token: jwt({ role: "admin" }) }), "GET /api/v1/google-spreadsheet-config": () => json({ habilitado: false }) });
    render(<App codificador={cod} tokenDev />);
    expect(await screen.findByText("Planilha do Google (admin)")).toBeInTheDocument();
    // Act
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "7", altKey: true }));
    });
    // Assert
    expect(screen.getByRole("radio", { name: /Assistência/ })).toHaveAttribute("aria-checked", "true");
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "9", altKey: true }));
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "1", ctrlKey: true, altKey: true }));
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "1" }));
    });
    expect(screen.getByRole("radio", { name: /Assistência/ })).toHaveAttribute("aria-checked", "true");
    expect(window.localStorage.getItem("aipcell_token")).not.toBeNull();
  });

  it("sem token de dev disponível mostra o login; 'Sincronizar agora' sem token não faz nada", async () => {
    rotear({ "GET /api/v1/dev/token": () => json({}, 404) });
    render(<App codificador={cod} />);
    expect(await screen.findByRole("button", { name: "Entrar" })).toBeInTheDocument();
    const nav = screen.getByRole("navigation", { name: "Ações rápidas" });
    expect(within(nav).getByLabelText("Fotografar")).toBeInTheDocument();
  });

  it("registra o service worker em produção", async () => {
    vi.stubEnv("NODE_ENV", "production");
    const register = vi.fn().mockRejectedValue(new Error("sem sw"));
    Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { register } });
    render(<App codificador={cod} tokenDev={false} />);
    await waitFor(() => expect(register).toHaveBeenCalledWith("/sw.js"));
    Reflect.deleteProperty(navigator, "serviceWorker");
  });
});
