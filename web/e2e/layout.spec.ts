import { expect, test } from "@playwright/test";

import { abrir, botaoSalvar, ehDesktop, fixture, semRolagemHorizontal, token, ultimaCaptura } from "./apoio";

test.describe("celular (balcão, uma mão)", () => {
  test.beforeEach(({}, info) => test.skip(ehDesktop(info), "só no celular"));

  test("barra inferior fixa, câmera traseira e alvos de toque ≥ 44px", async ({ page }) => {
    // Arrange
    await abrir(page, "operador");
    const barra = page.getByRole("navigation", { name: "Ações rápidas" });

    // Act
    await page.mouse.wheel(0, 2000);

    // Assert: the bar stays on screen at the bottom
    await expect(barra).toBeInViewport();
    const caixa = (await barra.boundingBox())!;
    const altura = page.viewportSize()!.height;
    expect(caixa.y + caixa.height).toBeGreaterThanOrEqual(altura - 2);
    await expect(barra.getByRole("link", { name: /Fila offline/ })).toBeVisible();
    await expect(barra.getByRole("button", { name: "Salvar e gerar QR" })).toBeVisible();
    await expect(page.locator("#camera-captura")).toHaveAttribute("capture", "environment");
    await expect(page.locator("#camera-captura")).toHaveAttribute("accept", /image\/jpeg/);

    const pequenos = await page.evaluate(() =>
      [...document.querySelectorAll('button, a[href], input:not([type=hidden]):not([type=file]), select, label[for="camera-captura"]')]
        .filter((e) => {
          const b = e.getBoundingClientRect();
          const s = getComputedStyle(e);
          return b.width > 0 && b.height > 0 && s.visibility !== "hidden" && !e.closest("details:not([open])");
        })
        .filter((e) => {
          const b = e.getBoundingClientRect();
          return b.height < 43.5 || b.width < 43.5;
        })
        .map((e) => `${e.tagName.toLowerCase()} "${(e.textContent ?? e.getAttribute("aria-label") ?? "").trim().slice(0, 30)}" ${Math.round(e.getBoundingClientRect().width)}x${Math.round(e.getBoundingClientRect().height)}`),
    );
    expect(pequenos, "alvos de toque menores que 44px").toEqual([]);
    await semRolagemHorizontal(page);
  });

  test("abas roláveis numa linha e fila acessível pela barra", async ({ page }) => {
    // Arrange
    await abrir(page, "operador");

    const abas = page.getByRole("radiogroup", { name: "Categoria" }).getByRole("radio");

    // Act
    await page.getByRole("radio", { name: /Acessórios Gerais/ }).click();

    // Assert: one swipeable row, the chosen tab scrolled into view
    await expect(page.getByRole("radio", { name: /Acessórios Gerais/ })).toHaveAttribute("aria-checked", "true");
    await expect(page.getByRole("radio", { name: /Acessórios Gerais/ })).toBeInViewport();
    await expect(page.getByLabel("Nome do produto", { exact: true })).toHaveAttribute("placeholder", /.+/);
    const alturas = await abas.evaluateAll((es) => new Set(es.map((e) => Math.round(e.getBoundingClientRect().top))).size);
    expect(alturas).toBe(1);
    await page.getByRole("navigation", { name: "Ações rápidas" }).getByRole("link", { name: /Fila offline/ }).click();
    await expect(page.locator("#fila")).toBeInViewport();
    await semRolagemHorizontal(page);
  });
});

test.describe("desktop (caixa)", () => {
  test.beforeEach(({}, info) => test.skip(!ehDesktop(info), "só no desktop"));

  test("duas colunas: formulário e etiqueta lado a lado; 7 abas visíveis", async ({ page }) => {
    // Arrange + Act
    await abrir(page, "admin");

    // Assert
    const form = (await page.locator("#form-captura").boundingBox())!;
    const preview = (await page.getByText(/A etiqueta com QR Code aparece aqui/).boundingBox())!;
    expect(preview.x).toBeGreaterThan(form.x + form.width - 1);
    expect(Math.abs(preview.y - form.y)).toBeLessThan(400);
    const abas = page.getByRole("radiogroup", { name: "Categoria" }).getByRole("radio");
    await expect(abas).toHaveCount(7);
    for (const r of await abas.all()) await expect(r).toBeInViewport();
    await expect(page.getByRole("navigation", { name: "Ações rápidas" })).toBeHidden();
    await expect(page.getByText("Planilha do Google (admin)")).toBeVisible();
    await expect(page.getByRole("table")).toBeVisible();
    await semRolagemHorizontal(page);
  });

  test("arrastar e soltar a foto, Alt+número troca a aba e Ctrl+Enter salva", async ({ page }) => {
    // Arrange
    const t = token("operador");
    await abrir(page, null, t);
    await page.keyboard.press("Alt+4");
    await expect(page.getByRole("radio", { name: /Capas & Proteção/ })).toHaveAttribute("aria-checked", "true");
    const bytes = (await import("node:fs")).readFileSync(fixture("carregador.jpg")).toString("base64");
    const dados = await page.evaluateHandle((b64) => {
      const dt = new DataTransfer();
      const bin = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
      dt.items.add(new File([bin], "capa.jpg", { type: "image/jpeg" }));
      return dt;
    }, bytes);

    // Act
    await page.getByTestId("area-soltar").dispatchEvent("drop", { dataTransfer: dados });
    await expect(page.getByAltText("Foto 1")).toBeVisible();
    const sku = `CAP-D${Date.now().toString(36).slice(-5).toUpperCase()}`;
    await page.getByLabel("Nome do produto", { exact: true }).fill("Capa anti-impacto transparente");
    await page.getByLabel("SKU / código", { exact: true }).fill(sku);
    await page.getByLabel("Preço de venda", { exact: true }).fill("29,90");
    await page.getByLabel("Locação", { exact: true }).fill("Expositor C (Capas)");
    await page.keyboard.press("Control+Enter");

    // Assert
    await expect(page.locator("aside").getByText("Na planilha")).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("img", { name: /Etiqueta com QR Code de Capa anti-impacto/ })).toBeVisible();
    await ultimaCaptura(t, sku);
    await page.getByLabel("Filtrar por categoria", { exact: true }).selectOption({ label: "Capas & Proteção" });
    await expect(page.getByRole("table").getByText(sku)).toBeVisible();
    await expect(botaoSalvar(page)).toBeVisible();
    await semRolagemHorizontal(page);
  });
});
