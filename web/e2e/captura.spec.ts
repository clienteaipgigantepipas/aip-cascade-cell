import { expect, test } from "@playwright/test";

import {
  FOTOS,
  abrir,
  adicionarFoto,
  baixarEtiqueta,
  botaoSalvar,
  esperarLinha,
  fixture,
  semRolagemHorizontal,
  skuUnico,
  token,
  ultimaCaptura,
} from "./apoio";

test.describe("captura de ponta a ponta (stack real)", () => {
  test("produto: foto → etiqueta com QR do Pillow → linha na planilha", async ({ page }, info) => {
    // Arrange
    const t = token("operador");
    const sku = skuUnico("CAR", info);
    await abrir(page, null, t);
    await page.getByRole("radio", { name: /Carregadores & Fontes/ }).click();
    await adicionarFoto(page, info, fixture("carregador.jpg"));
    await expect(page.getByAltText("Foto 1")).toBeVisible();
    await page.getByLabel("Nome do produto", { exact: true }).fill("Carregador Turbo 20W USB-C");
    await page.getByLabel("SKU / código", { exact: true }).fill(sku);
    await page.getByLabel("Modelo compatível", { exact: true }).fill("iPhone 13 / Tela");
    await page.getByLabel("Preço de venda", { exact: true }).fill("59,90");
    await page.getByLabel("Locação", { exact: true }).fill("Prateleira B1 (Fontes) – gaveta 2");
    await semRolagemHorizontal(page);

    // Act
    await botaoSalvar(page).click();

    // Assert: saved locally at once, then synced
    await expect(page.getByLabel("Nome do produto", { exact: true })).toHaveValue("");
    await expect(page.getByLabel("Locação", { exact: true })).toHaveValue("Prateleira B1 (Fontes) – gaveta 2");
    await expect(page.locator("aside").getByText("Na planilha")).toBeVisible({ timeout: 30_000 });
    await expect(page.getByAltText("Etiqueta com QR Code de Carregador Turbo 20W USB-C")).toBeVisible();

    // the label is the real Pillow PNG and its QR opens the 1st photo
    const etiqueta = await baixarEtiqueta(page);
    expect([etiqueta.largura, etiqueta.altura]).toEqual([800, 600]);
    expect(etiqueta.qr).toMatch(new RegExp(`^${FOTOS}/captures/[0-9a-f-]+/foto-1\\.jpg$`));
    const foto = await page.request.get(etiqueta.qr.replace(FOTOS, "http://127.0.0.1:18080"));
    expect(foto.ok()).toBe(true);
    expect((await foto.body()).subarray(0, 3)).toEqual(Buffer.from([0xff, 0xd8, 0xff]));

    // the worker appended the row in the right tab with the exact columns
    const { request_id } = await ultimaCaptura(t, sku);
    const linha = await esperarLinha("Carregadores & Fontes", request_id);
    expect(linha[0]).toBe(sku);
    expect(linha[1]).toBe("Carregador Turbo 20W USB-C");
    expect(linha[3]).toBe("iPhone 13 / Tela");
    expect(linha[6]).toBe("R$ 59,90");
    expect(linha[7]).toBe(etiqueta.qr); // H = FOTO 1 = what the QR opens
    expect(linha[10]).toMatch(new RegExp(`^${FOTOS}/captures/[0-9a-f-]+/qrcode\\.png$`));
    expect(linha[11]).toBe("Prateleira B1 (Fontes) – gaveta 2");
    expect(linha[12]).toMatch(/^\d{2}\/\d{2}\/\d{4} \d{2}:\d{2}$/);

    // and shows in the history
    await expect(page.getByText(sku).first()).toBeVisible();
    await semRolagemHorizontal(page);
  });

  test("OS de assistência: técnico só vê a aba de OS; sem valor do serviço; telefone mascarado", async ({ page }, info) => {
    // Arrange
    const t = token("tecnico");
    const os = skuUnico("OS", info);
    await abrir(page, null, t);
    await expect(page.getByRole("radiogroup", { name: "Categoria" }).getByRole("radio")).toHaveCount(1);
    await expect(page.getByRole("radio", { name: /Assistência Técnica/ })).toHaveAttribute("aria-checked", "true");
    await adicionarFoto(page, info, fixture("aparelho.png"));
    await page.getByRole("radio", { name: "Troca de tela" }).click();
    await page.getByLabel("Aparelho", { exact: true }).fill("Galaxy A54 (5G) / Preto");
    await page.getByLabel("Nº da OS", { exact: true }).fill(os);
    await page.getByLabel("Defeito relatado", { exact: true }).fill("Tela trincada após queda; touch falhando à direita");
    await page.getByLabel("Cliente", { exact: true }).fill("José Antônio");
    await page.getByLabel("Telefone do cliente", { exact: true }).fill("(11) 98765-4321");
    await page.getByLabel("Orçamento", { exact: true }).fill("380");
    await page.getByLabel("Prazo de entrega", { exact: true }).fill("2027-01-10");
    await page.getByLabel("Onde fica o aparelho", { exact: true }).fill("Bancada 1 / Gaveta 3");
    // "Valor do serviço" stays empty: optional at intake (only the quote)

    // Act
    await botaoSalvar(page).click();

    // Assert
    await expect(page.getByAltText("Etiqueta com QR Code de Troca de tela Galaxy A54 (5G) / Preto")).toBeVisible({ timeout: 30_000 });
    const { request_id } = await ultimaCaptura(t, os);
    const linha = await esperarLinha("Assistência Técnica (OS Básica)", request_id);
    expect(linha[0]).toBe(os);
    expect(linha[1]).toBe("Troca de tela Galaxy A54 (5G) / Preto"); // empty description is filled
    expect(linha[3]).toBe("Galaxy A54 (5G) / Preto");
    expect(linha[5]).toBe("José Antônio");
    expect(linha[6]).toBe("(11) 9****-4321");
    expect(linha[7]).toMatch(/\/foto-1\.png$/);
    expect(linha[14]).toBe(""); // O = PREÇO, empty until the service is closed
    expect(linha[15]).toBe("R$ 380,00");
    expect(linha[16]).toBe("10/01/2027");
    await semRolagemHorizontal(page);
  });

  test("validação: campos vazios e foto falsa são barrados no aparelho", async ({ page }, info) => {
    // Arrange
    let enviou = false;
    page.on("request", (r) => {
      if (r.url().includes("/api/v1/capturas") && r.method() === "POST") enviou = true;
    });
    await abrir(page, "operador");

    // Act
    await botaoSalvar(page).click();

    // Assert
    await expect(page.getByLabel("Nome do produto", { exact: true })).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByLabel("Nome do produto", { exact: true })).toBeFocused();
    await expect(page.getByText("Obrigatório").first()).toBeVisible();
    await page.locator(ehCamera(info)).setInputFiles(fixture("falsa.jpg"));
    await expect(page.getByRole("alert").filter({ hasText: "JPEG ou PNG" })).toBeVisible();
    expect(enviou).toBe(false);
    await semRolagemHorizontal(page);
  });

  test("offline: guarda na fila e envia sozinho quando a internet volta", async ({ page, context }, info) => {
    // Arrange
    const t = token("operador");
    const sku = skuUnico("FON", info);
    await abrir(page, null, t);
    await context.setOffline(true);
    await expect(page.getByRole("status").filter({ hasText: /^Offline$/ })).toBeVisible();
    await adicionarFoto(page, info, fixture("carregador.jpg"));
    await page.getByLabel("Nome do produto", { exact: true }).fill("Fone Bluetooth Neckband");
    await page.getByLabel("SKU / código", { exact: true }).fill(sku);
    await page.getByLabel("Preço de venda", { exact: true }).fill("89,00");
    await page.getByLabel("Locação", { exact: true }).fill("Vitrine 1");

    // Act
    await botaoSalvar(page).click();

    // Assert: kept in the queue while offline
    await expect(page.getByText(/Envia quando a internet voltar/)).toBeVisible();
    await expect(page.locator("#fila li").getByText("Aguardando envio")).toBeVisible();
    await expect(page.locator("#fila").getByText("Fone Bluetooth Neckband")).toBeVisible();
    await semRolagemHorizontal(page);

    // back online: syncs on its own
    await context.setOffline(false);
    await expect(page.getByRole("status").filter({ hasText: /^Online$/ })).toBeVisible();
    await expect(page.locator("#fila").getByText(/Tudo enviado/)).toBeVisible({ timeout: 30_000 });
    const { request_id } = await ultimaCaptura(t, sku);
    const linha = await esperarLinha("Fones de Ouvido", request_id);
    expect(linha[1]).toBe("Fone Bluetooth Neckband");
  });

  test("401: token recusado pausa a fila, pede login e retoma sem perder a captura", async ({ page }, info) => {
    // Arrange: a token signed with another secret (as if revoked). The history GET is held back so the
    // first 401 comes from the real API in the middle of the sync (presign), not from the history load.
    const sku = skuUnico("ADP", info);
    await page.route(/\/api\/v1\/capturas\?/, (r) => r.abort());
    await abrir(page, null, token("operador", "outro-segredo-de-teste-com-mais-de-32-bytes-xx"));
    await page.getByRole("radio", { name: /Adaptadores/ }).click();
    await adicionarFoto(page, info, fixture("carregador.jpg"));
    await page.getByLabel("Nome do produto", { exact: true }).fill("Adaptador OTG USB-C");
    await page.getByLabel("SKU / código", { exact: true }).fill(sku);
    await page.getByLabel("Preço de venda", { exact: true }).fill("19,90");
    await page.getByLabel("Locação", { exact: true }).fill("Gancho 4");

    // Act
    await botaoSalvar(page).click();

    // Assert: paused, asks for login, the capture is still on the device
    await expect(page.getByText(/sessão expirou/)).toBeVisible({ timeout: 20_000 });
    await expect(page.locator("#fila li").getByText("Precisa entrar de novo")).toBeVisible();

    // log in again: the queue resumes by itself
    await page.unroute(/\/api\/v1\/capturas\?/);
    const t = token("operador");
    await page.getByLabel("Token de acesso", { exact: true }).fill(t);
    await page.getByRole("button", { name: "Entrar" }).click();
    await expect(page.locator("#fila").getByText(/Tudo enviado/)).toBeVisible({ timeout: 30_000 });
    const { request_id } = await ultimaCaptura(t, sku);
    await esperarLinha("Adaptadores & Conectividade", request_id);
  });
});

const ehCamera = (info: { project: { name: string } }) =>
  info.project.name.startsWith("desktop") ? 'input[type="file"][multiple]' : "#camera-captura";
