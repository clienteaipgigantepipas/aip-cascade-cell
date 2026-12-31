"use client";

import { useMemo, useState } from "react";

import type { ItemFila, StatusFila } from "@/lib/fila/db";
import { abaDe, descartar, emEnvio, tentarDeNovo } from "@/lib/fila/sync";
import { baixarArquivo, filaParaCSV, filaParaJSON } from "@/lib/exportar";
import { mensagemErro } from "@/lib/rascunho";

const ROTULO: Record<StatusFila, { texto: string; classe: string }> = {
  PENDING: { texto: "Aguardando envio", classe: "bg-amber-100 text-amber-800" },
  AUTH_REQUIRED: { texto: "Precisa entrar de novo", classe: "bg-violet-100 text-violet-800" },
  REJECTED: { texto: "Recusada", classe: "bg-rose-100 text-rose-800" },
  RETRY_EXHAUSTED: { texto: "Tentativas esgotadas", classe: "bg-slate-200 text-slate-800" },
};

interface Props {
  itens: ItemFila[];
  online: boolean;
  aoSincronizar: () => void;
}

function hora(ms: number): string {
  return new Date(ms).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" });
}

/** Offline queue: what is still on this device, why, and what to do. */
export default function PainelFila({ itens, online, aoSincronizar }: Props) {
  const [filtro, setFiltro] = useState<StatusFila | "">("");
  const visiveis = useMemo(() => (filtro ? itens.filter((i) => i.status === filtro) : itens), [itens, filtro]);
  const carimbo = new Date().toISOString().slice(0, 16).replace(/[:T]/g, "-");

  return (
    <section id="fila" aria-labelledby="titulo-fila" className="space-y-4 rounded-3xl border border-slate-200 bg-white p-4 shadow-sm sm:p-6">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 id="titulo-fila" className="text-lg font-semibold">
            Fila offline <span className="ml-1 rounded-full bg-slate-100 px-2 py-0.5 text-sm text-slate-600">{itens.length}</span>
          </h2>
          <p className="text-sm text-slate-500">Fica guardada neste aparelho até chegar na planilha.</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <button type="button" disabled={!online || itens.length === 0} onClick={aoSincronizar} className="alvo-toque rounded-xl bg-marca-700 px-4 py-2 text-sm font-semibold text-white disabled:opacity-50">
            Sincronizar agora
          </button>
          <button type="button" disabled={itens.length === 0} onClick={() => baixarArquivo(filaParaCSV(itens), `fila-${carimbo}.csv`, "text/csv")} className="alvo-toque rounded-xl border border-slate-300 px-3 py-2 text-sm font-medium disabled:opacity-50">
            CSV
          </button>
          <button type="button" disabled={itens.length === 0} onClick={() => baixarArquivo(filaParaJSON(itens), `fila-${carimbo}.json`, "application/json")} className="alvo-toque rounded-xl border border-slate-300 px-3 py-2 text-sm font-medium disabled:opacity-50">
            JSON
          </button>
        </div>
      </header>

      {itens.length > 0 && (
        <label className="flex items-center gap-2 text-sm text-slate-600">
          Mostrar
          <select aria-label="Filtrar fila por status" className="min-h-11 max-w-full min-w-0 rounded-xl border border-slate-300 bg-white px-3 py-1.5 text-base text-slate-900 focus:border-marca-600 focus:ring-2 focus:ring-marca-200 focus:outline-none" value={filtro} onChange={(e) => setFiltro(e.target.value as StatusFila | "")}>
            <option value="">Todas</option>
            {(Object.keys(ROTULO) as StatusFila[]).map((s) => (
              <option key={s} value={s}>
                {ROTULO[s].texto}
              </option>
            ))}
          </select>
        </label>
      )}

      {visiveis.length === 0 ? (
        <p className="rounded-2xl bg-emerald-50 px-4 py-3 text-sm text-emerald-800">{itens.length === 0 ? "Tudo enviado. Nenhuma captura pendente." : "Nada com esse status."}</p>
      ) : (
        <ul className="divide-y divide-slate-100">
          {visiveis.map((i) => (
            <li key={i.id} className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center sm:justify-between">
              <div className="min-w-0">
                <p className="truncate font-medium">{i.rascunho.nome || i.rascunho.sku}</p>
                <p className="text-xs text-slate-500">
                  {abaDe(i.rascunho.categoria)} · {i.rascunho.sku} · {hora(i.criadoEm)}
                  {i.tentativas > 0 && ` · ${i.tentativas} tentativa${i.tentativas > 1 ? "s" : ""}`}
                </p>
                {i.ultimoErro && (
                  <p className={`mt-1 text-xs ${i.status === "PENDING" ? "text-amber-700" : "text-rose-700"}`}>
                    {i.status === "PENDING" ? `Última falha: ${i.ultimoErro}` : i.ultimoErro}
                  </p>
                )}
                {i.errosCampos && i.errosCampos.length > 0 && (
                  <ul className="mt-1 text-xs text-rose-700">
                    {i.errosCampos.map((e) => (
                      <li key={`${e.campo}-${e.codigo}`}>
                        {e.campo}: {mensagemErro(e.codigo)}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
              <div className="flex shrink-0 items-center gap-2">
                {emEnvio.has(i.id) ? (
                  <span className="rounded-full bg-sky-100 px-2.5 py-1 text-xs font-semibold text-sky-800">Enviando…</span>
                ) : (
                  <span className={`rounded-full px-2.5 py-1 text-xs font-semibold ${ROTULO[i.status].classe}`}>{ROTULO[i.status].texto}</span>
                )}
                {(i.status === "REJECTED" || i.status === "RETRY_EXHAUSTED") && (
                  <button type="button" onClick={() => void tentarDeNovo(i.id)} className="alvo-toque rounded-lg border border-slate-300 px-3 text-sm">
                    Tentar de novo
                  </button>
                )}
                {i.status === "REJECTED" && (
                  <button
                    type="button"
                    onClick={() => {
                      if (window.confirm("Descartar esta captura? Ela não foi para a planilha.")) void descartar(i.id);
                    }}
                    className="alvo-toque rounded-lg px-3 text-sm text-rose-700 hover:bg-rose-50"
                  >
                    Descartar
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
