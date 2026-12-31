"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { buscarHistorico, type ResumoCaptura } from "@/lib/api";
import { CATEGORIAS } from "@/lib/contracts/catalogo";
import { abaDe } from "@/lib/fila/sync";
import { ErroSync } from "@/lib/http";
import { formatarCentavos } from "@/lib/rascunho";

const STATUS: Record<ResumoCaptura["status"], { texto: string; classe: string }> = {
  PENDING: { texto: "Indo p/ planilha", classe: "bg-amber-100 text-amber-800" },
  SYNCED: { texto: "Na planilha", classe: "bg-emerald-100 text-emerald-800" },
  FAILED: { texto: "Falhou", classe: "bg-rose-100 text-rose-800" },
};

/** While a row is still on its way to the sheet, refresh quietly: every 3 s,
 * then every 30 s after 2 min (sheet down for a while), paused while hidden. */
export const INTERVALO_STATUS_MS = 3_000;
export const INTERVALO_STATUS_LENTO_MS = 30_000;
export const JANELA_RAPIDA_MS = 2 * 60_000;

/** First page refreshed in place: statuses updated by id, new rows on top, older loaded pages kept. */
export function mesclarPrimeiraPagina(atuais: ResumoCaptura[], novas: ResumoCaptura[]): ResumoCaptura[] {
  const porId = new Map(novas.map((n) => [n.id, n]));
  const conhecidas = new Set(atuais.map((a) => a.id));
  return [...novas.filter((n) => !conhecidas.has(n.id)), ...atuais.map((a) => porId.get(a.id) ?? a)];
}

interface Props {
  token: string;
  /** bump to reload (a capture was synced) */
  versao: number;
  aoExpirar: () => void;
}

/** History from the API with a category filter. Table on desktop, cards on mobile. */
export default function TabelaHistorico({ token, versao, aoExpirar }: Props) {
  const [categoria, setCategoria] = useState("");
  const [linhas, setLinhas] = useState<ResumoCaptura[]>([]);
  const [proximo, setProximo] = useState<string>();
  const [estado, setEstado] = useState<"carregando" | "ok" | "erro">("carregando");

  const carregar = useCallback(
    async (antes?: string) => {
      setEstado("carregando");
      try {
        const p = await buscarHistorico(token, { ...(categoria ? { categoria } : {}), ...(antes ? { antes } : {}), limite: 20 });
        setLinhas((a) => (antes ? [...a, ...p.capturas] : p.capturas));
        setProximo(p.proximo);
        setEstado("ok");
      } catch (e) {
        if (e instanceof ErroSync && e.status === 401) aoExpirar();
        setEstado("erro");
      }
    },
    [token, categoria, aoExpirar],
  );

  useEffect(() => {
    void carregar();
  }, [carregar, versao]);

  // quiet status refresh while something is still "Indo p/ planilha"
  const temPendente = linhas.some((l) => l.status === "PENDING");
  const pendenteDesde = useRef<number | undefined>(undefined);
  useEffect(() => {
    if (!temPendente) {
      pendenteDesde.current = undefined;
      return;
    }
    pendenteDesde.current ??= Date.now();
    let ativo = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const agendar = () => {
      const lento = Date.now() - (pendenteDesde.current ?? Date.now()) > JANELA_RAPIDA_MS;
      timer = setTimeout(tique, lento ? INTERVALO_STATUS_LENTO_MS : INTERVALO_STATUS_MS);
    };
    const tique = async () => {
      if (!ativo) return;
      if (document.visibilityState === "visible") {
        try {
          const p = await buscarHistorico(token, { ...(categoria ? { categoria } : {}), limite: 20 });
          if (!ativo) return;
          setLinhas((a) => mesclarPrimeiraPagina(a, p.capturas));
        } catch (e) {
          if (!ativo) return;
          if (e instanceof ErroSync && e.status === 401) {
            aoExpirar();
            return;
          }
          // transient: keep the rows shown and try on the next tick
        }
      }
      agendar();
    };
    agendar();
    return () => {
      ativo = false;
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [temPendente, token, categoria, aoExpirar]);

  return (
    <section aria-labelledby="titulo-historico" className="space-y-4 rounded-3xl border border-slate-200 bg-white p-4 shadow-sm sm:p-6">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="titulo-historico" className="text-lg font-semibold">
          Histórico
        </h2>
        <label className="flex min-w-0 items-center gap-2 text-sm text-slate-600">
          Categoria
          <select aria-label="Filtrar por categoria" className="min-h-11 max-w-full min-w-0 rounded-xl border border-slate-300 bg-white px-3 py-1.5 text-base text-slate-900 focus:border-marca-600 focus:ring-2 focus:ring-marca-200 focus:outline-none" value={categoria} onChange={(e) => setCategoria(e.target.value)}>
            <option value="">Todas</option>
            {CATEGORIAS.map((c) => (
              <option key={c.slug} value={c.slug}>
                {c.aba}
              </option>
            ))}
          </select>
        </label>
      </header>

      {estado === "erro" && linhas.length === 0 && <p className="text-sm text-slate-500">Histórico indisponível agora (sem conexão com a API).</p>}

      <ul className="divide-y divide-slate-100 lg:hidden">
        {linhas.map((l) => (
          <li key={l.id} className="flex items-center justify-between gap-3 py-3">
            <div className="min-w-0">
              <p className="truncate font-medium">{l.nome}</p>
              <p className="text-xs text-slate-500">
                {abaDe(l.categoria)} · {l.sku}
              </p>
            </div>
            <span className={`shrink-0 rounded-full px-2.5 py-1 text-xs font-semibold ${STATUS[l.status].classe}`}>{STATUS[l.status].texto}</span>
          </li>
        ))}
      </ul>

      <div className="hidden overflow-x-auto lg:block">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-slate-200 text-xs tracking-wide text-slate-500 uppercase">
            <tr>
              <th className="py-2 pr-3 font-medium">Item</th>
              <th className="py-2 pr-3 font-medium">Aba</th>
              <th className="py-2 pr-3 font-medium">SKU</th>
              <th className="py-2 pr-3 font-medium">Locação</th>
              <th className="py-2 pr-3 text-right font-medium">Preço</th>
              <th className="py-2 pr-3 font-medium">Quando</th>
              <th className="py-2 font-medium">Status</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {linhas.map((l) => (
              <tr key={l.id}>
                <td className="max-w-56 truncate py-2.5 pr-3 font-medium">{l.nome}</td>
                <td className="py-2.5 pr-3 text-slate-600">{abaDe(l.categoria)}</td>
                <td className="py-2.5 pr-3 font-mono text-xs">{l.sku}</td>
                <td className="max-w-40 truncate py-2.5 pr-3 text-slate-600">{l.locacao}</td>
                <td className="py-2.5 pr-3 text-right tabular-nums">{l.preco_centavos == null ? "—" : formatarCentavos(l.preco_centavos)}</td>
                <td className="py-2.5 pr-3 whitespace-nowrap text-slate-600">{new Date(l.created_at).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}</td>
                <td className="py-2.5">
                  <span className={`rounded-full px-2.5 py-1 text-xs font-semibold ${STATUS[l.status].classe}`}>{STATUS[l.status].texto}</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {estado === "ok" && linhas.length === 0 && <p className="text-sm text-slate-500">Nenhuma captura ainda.</p>}
      {proximo && (
        <button type="button" disabled={estado === "carregando"} onClick={() => void carregar(proximo)} className="alvo-toque w-full rounded-xl border border-slate-300 py-2 text-sm font-medium disabled:opacity-50">
          {estado === "carregando" ? "Carregando..." : "Carregar mais"}
        </button>
      )}
    </section>
  );
}
