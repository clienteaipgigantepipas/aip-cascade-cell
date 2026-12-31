import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { ResumoCaptura } from "@/lib/api";
import type { Etiqueta, ItemFila } from "@/lib/fila/db";
import { rascunhoVazio } from "@/lib/rascunho";
import { jpeg, json, jwt, png, rotear } from "@/test/util";

import ConectarToken from "./ConectarToken";
import PainelFila from "./PainelFila";
import PainelGoogle from "./PainelGoogle";
import PreviewEtiqueta from "./PreviewEtiqueta";
import TabelaHistorico, { INTERVALO_STATUS_MS, mesclarPrimeiraPagina } from "./TabelaHistorico";

const sincronizar = vi.hoisted(() => ({ tentarDeNovo: vi.fn(), descartar: vi.fn() }));
vi.mock("@/lib/fila/sync", async (importar) => ({ ...(await importar<typeof import("@/lib/fila/sync")>()), ...sincronizar }));

const item = (alt: Partial<ItemFila> = {}): ItemFila => ({
  id: "i1",
  requestId: "r1",
  criadoEm: Date.now(),
  rascunho: { ...rascunhoVazio("fones"), sku: "FON-1", nome: "Fone", locacao: "A1", precoCentavos: 100 },
  fotos: [jpeg()],
  status: "PENDING",
  tentativas: 0,
  proximaTentativaEm: 0,
  fotosEnviadas: [],
  ...alt,
});

const etiqueta = (alt: Partial<Etiqueta> = {}): Etiqueta => ({
  requestId: "r0",
  criadoEm: 1,
  categoria: "capas_protecao",
  sku: "CAP-9",
  nome: "Capa anti-impacto",
  png: png(),
  qrCodeUrl: "https://b.test/captures/x/qrcode.png",
  fotoUrl: "https://b.test/captures/x/foto-1.jpg",
  ...alt,
});

describe("PainelFila", () => {
  it("vazia diz que está tudo enviado", () => {
    render(<PainelFila itens={[]} online aoSincronizar={vi.fn()} />);
    expect(screen.getByText(/Tudo enviado/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sincronizar agora" })).toBeDisabled();
  });

  it("mostra status, erro e campos; tentar de novo, descartar, filtrar e exportar", async () => {
    // Arrange
    const u = userEvent.setup();
    const aoSincronizar = vi.fn();
    const itens = [
      item({ id: "a", status: "REJECTED", ultimoErro: "Falha ao salvar a captura (HTTP 400)", errosCampos: [{ campo: "sku", codigo: "invalido" }], tentativas: 1 }),
      item({ id: "b", status: "RETRY_EXHAUSTED", tentativas: 8, rascunho: { ...rascunhoVazio("assistencia_tecnica"), sku: "OS-1", nome: "" } }),
      item({ id: "c", status: "AUTH_REQUIRED" }),
      item({ id: "d" }),
    ];
    vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    const clique = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    render(<PainelFila itens={itens} online aoSincronizar={aoSincronizar} />);
    const lista = screen.getAllByRole("list")[0]!;
    // Act + Assert
    expect(within(lista).getByText("Recusada")).toBeInTheDocument();
    expect(within(lista).getByText("Tentativas esgotadas")).toBeInTheDocument();
    expect(within(lista).getByText("Precisa entrar de novo")).toBeInTheDocument();
    expect(screen.getByText("sku: Valor inválido")).toBeInTheDocument();
    expect(screen.getByText(/8 tentativas/)).toBeInTheDocument();
    expect(screen.getByText("OS-1")).toBeInTheDocument();
    await u.click(screen.getAllByRole("button", { name: "Tentar de novo" })[0]!);
    expect(sincronizar.tentarDeNovo).toHaveBeenCalledWith("a");
    await u.click(screen.getByRole("button", { name: "Descartar" }));
    await u.click(screen.getByRole("button", { name: "Descartar" }));
    expect(sincronizar.descartar).toHaveBeenCalledTimes(1);
    await u.click(screen.getByRole("button", { name: "Sincronizar agora" }));
    expect(aoSincronizar).toHaveBeenCalled();
    await u.click(screen.getByRole("button", { name: "CSV" }));
    await u.click(screen.getByRole("button", { name: "JSON" }));
    expect(clique).toHaveBeenCalledTimes(2);
    await u.selectOptions(screen.getByRole("combobox"), "PENDING");
    expect(screen.getAllByRole("listitem")).toHaveLength(1);
    await u.selectOptions(screen.getByRole("combobox"), "");
    expect(screen.getAllByRole("listitem").length).toBeGreaterThan(3);
  });

  it("filtro sem resultados", async () => {
    const u = userEvent.setup();
    render(<PainelFila itens={[item()]} online={false} aoSincronizar={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Sincronizar agora" })).toBeDisabled();
    await u.selectOptions(screen.getByRole("combobox"), "REJECTED");
    expect(screen.getByText("Nada com esse status.")).toBeInTheDocument();
  });
});

describe("PreviewEtiqueta", () => {
  it("vazia, pendente sem QR, pendente com PNG e sincronizada", async () => {
    // Arrange
    const imprimir = vi.spyOn(window, "print").mockImplementation(() => undefined);
    const u = userEvent.setup();
    const { rerender } = render(<PreviewEtiqueta etiqueta={undefined} pendente={undefined} />);
    expect(screen.getByText(/aparece aqui/)).toBeInTheDocument();
    // Act + Assert
    rerender(<PreviewEtiqueta etiqueta={etiqueta()} pendente={item()} />);
    expect(screen.getByText("Na fila")).toBeInTheDocument();
    expect(screen.getByAltText("1ª foto")).toBeInTheDocument();
    expect(screen.getByText("QR Code é gerado ao sincronizar")).toBeInTheDocument();
    rerender(<PreviewEtiqueta etiqueta={undefined} pendente={item({ qrPng: png() })} />);
    expect(await screen.findByAltText("Etiqueta com QR Code de Fone")).toBeInTheDocument();
    rerender(<PreviewEtiqueta etiqueta={etiqueta({ criadoEm: Date.now() + 10 })} pendente={item()} />);
    expect(screen.getByText("Na planilha")).toBeInTheDocument();
    expect(screen.getByText("Capas & Proteção")).toBeInTheDocument();
    await u.click(await screen.findByRole("button", { name: /Imprimir etiqueta/ }));
    expect(imprimir).toHaveBeenCalled();
    expect(screen.getByRole("link", { name: "Baixar PNG" })).toHaveAttribute("download", "etiqueta-CAP-9.png");
    rerender(<PreviewEtiqueta etiqueta={etiqueta({ png: new Blob([]) })} pendente={undefined} />);
    expect(screen.getByText("QR Code é gerado ao sincronizar")).toBeInTheDocument();
  });
});

const linha = (id: string, status = "SYNCED") => ({
  id,
  request_id: id,
  categoria: "fones",
  tipo: "PRODUTO",
  sku: `S-${id}`,
  nome: `Item ${id}`,
  locacao: "A1",
  preco_centavos: 3990,
  status,
  sincronizacao: "PROCESSED",
  tentativas: 1,
  foto_principal_url: "f",
  created_at: "2026-12-29T12:00:00Z",
});

describe("TabelaHistorico", () => {
  it("lista, filtra por categoria e carrega mais", async () => {
    // Arrange
    const u = userEvent.setup();
    const chamadas = rotear({
      "GET /api/v1/capturas": (url) =>
        url.includes("antes=") ? json({ capturas: [linha("3", "FAILED")] }) : url.includes("categoria=") ? json({ capturas: [] }) : json({ capturas: [linha("1"), linha("2", "PENDING")], proximo: "c" }),
    });
    render(<TabelaHistorico token="t" versao={0} aoExpirar={vi.fn()} />);
    // Act + Assert
    expect((await screen.findAllByText("Item 1")).length).toBe(2); // card + table row
    expect(screen.getAllByText("R$ 39,90")).toHaveLength(2);
    await u.click(screen.getByRole("button", { name: "Carregar mais" }));
    expect((await screen.findAllByText("Falhou")).length).toBeGreaterThan(0);
    await u.selectOptions(screen.getByLabelText("Filtrar por categoria"), "adaptadores");
    expect(await screen.findByText("Nenhuma captura ainda.")).toBeInTheDocument();
    expect(chamadas.at(-1)!.url).toContain("categoria=adaptadores");
  });

  it("enquanto há item indo p/ planilha, atualiza o status sozinho (sem refresh)", async () => {
    // Arrange
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let status: "PENDING" | "SYNCED" = "PENDING";
    const chamadas = rotear({ "GET /api/v1/capturas": () => json({ capturas: [linha("1", status)] }) });
    render(<TabelaHistorico token="t" versao={0} aoExpirar={vi.fn()} />);
    expect((await screen.findAllByText("Indo p/ planilha")).length).toBeGreaterThan(0);
    // Act: the worker writes the row; the next tick sees it
    status = "SYNCED";
    await vi.advanceTimersByTimeAsync(INTERVALO_STATUS_MS + 50);
    // Assert
    expect((await screen.findAllByText("Na planilha")).length).toBeGreaterThan(0);
    const depois = chamadas.length;
    await vi.advanceTimersByTimeAsync(INTERVALO_STATUS_MS * 3);
    expect(chamadas.length).toBe(depois); // nothing pending: polling stopped
    vi.useRealTimers();
  });

  it("mescla a 1ª página: atualiza por id, novas no topo, páginas antigas ficam", () => {
    const antigas = [linha("2", "PENDING"), linha("1", "SYNCED"), linha("0", "FAILED")];
    const r = mesclarPrimeiraPagina(antigas as ResumoCaptura[], [linha("3", "PENDING"), linha("2", "SYNCED")] as ResumoCaptura[]);
    expect(r.map((l) => [l.id, l.status])).toEqual([["3", "PENDING"], ["2", "SYNCED"], ["1", "SYNCED"], ["0", "FAILED"]]);
  });

  it("401 avisa a expiração; erro sem linhas mostra indisponível", async () => {
    const aoExpirar = vi.fn();
    rotear({ "GET /api/v1/capturas": () => json({}, 401) });
    render(<TabelaHistorico token="t" versao={0} aoExpirar={aoExpirar} />);
    await waitFor(() => expect(aoExpirar).toHaveBeenCalled());
    expect(await screen.findByText(/indisponível/)).toBeInTheDocument();
  });
});

describe("ConectarToken", () => {
  it("recusa token malformado sem chamar a API, mostra o motivo da API e limpa no sucesso", async () => {
    // Arrange
    const u = userEvent.setup();
    const aoConectar = vi.fn().mockResolvedValueOnce("Token inválido ou expirado.").mockResolvedValueOnce(null);
    render(<ConectarToken aoConectar={aoConectar} aviso="Sua sessão expirou." />);
    const campo = screen.getByLabelText("Token de acesso");
    expect(screen.getByText("Sua sessão expirou.")).toBeInTheDocument();
    // Act + Assert
    await u.type(campo, "lixo");
    await u.click(screen.getByRole("button", { name: "Entrar" }));
    expect(screen.getByRole("alert")).toHaveTextContent("3 partes");
    expect(aoConectar).not.toHaveBeenCalled();
    await u.clear(campo);
    await u.type(campo, jwt());
    await u.click(screen.getByRole("button", { name: "Entrar" }));
    expect(await screen.findByText("Token inválido ou expirado.")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Entrar" }));
    await waitFor(() => expect(campo).toHaveValue(""));
  });
});

describe("PainelGoogle", () => {
  it("mostra o estado, salva, desliga e mostra erros", async () => {
    // Arrange
    const u = userEvent.setup();
    let falhar = false;
    rotear({
      "GET /api/v1/google-spreadsheet-config": () => json({ habilitado: false }),
      "PUT /api/v1/google-spreadsheet-config": () => (falhar ? json({ detail: "compartilhe a planilha com a conta" }, 400) : json({ habilitado: true, spreadsheet_id: "1AbC" })),
      "DELETE /api/v1/google-spreadsheet-config": () => (falhar ? json({}, 500) : new Response(null, { status: 204 })),
    });
    render(<PainelGoogle token="t" />);
    expect(await screen.findByText("Não conectada")).toBeInTheDocument();
    // Act
    await u.click(screen.getByText("Planilha do Google (admin)"));
    await u.type(screen.getByLabelText("ID da planilha"), " 1AbC ");
    await u.type(screen.getByLabelText("JSON da conta de serviço"), "{{}");
    await u.click(screen.getByRole("button", { name: "Testar e salvar" }));
    // Assert
    expect(await screen.findByText(/Planilha conectada/)).toBeInTheDocument();
    expect(screen.getByText("Conectada · 1AbC")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Desligar" }));
    expect(await screen.findByText("Google Sheets desligado.")).toBeInTheDocument();
    falhar = true;
    await u.type(screen.getByLabelText("JSON da conta de serviço"), "{{}");
    await u.click(screen.getByRole("button", { name: "Testar e salvar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("compartilhe a planilha");
  });

  it("erro ao desligar e ao ler", async () => {
    const u = userEvent.setup();
    rotear({
      "GET /api/v1/google-spreadsheet-config": () => json({ habilitado: true, spreadsheet_id: "X" }),
      "DELETE /api/v1/google-spreadsheet-config": () => json({}, 500),
    });
    render(<PainelGoogle token="t" />);
    await u.click(await screen.findByText("Conectada · X"));
    await u.click(screen.getByRole("button", { name: "Desligar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("HTTP 500");
    rotear({ "GET /api/v1/google-spreadsheet-config": () => json({}, 403) });
    render(<PainelGoogle token="outro" />);
    expect((await screen.findAllByText("Não conectada")).length).toBeGreaterThan(0);
  });
});
