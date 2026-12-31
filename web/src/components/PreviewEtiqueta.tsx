"use client";

import { abaDe } from "@/lib/fila/sync";
import type { Etiqueta, ItemFila } from "@/lib/fila/db";

import { IconeImprimir, IconeQR } from "./icones";
import { useUrlObjeto } from "./useUrlObjeto";

interface Props {
  /** label of the last synced capture */
  etiqueta: Etiqueta | undefined;
  /** the capture that was just queued (shown while its QR is not ready) */
  pendente: ItemFila | undefined;
}

/** Desktop right column / mobile card: 1st photo and the Pillow label side by side. */
export default function PreviewEtiqueta({ etiqueta, pendente }: Props) {
  const mostrarPendente = pendente !== undefined && (etiqueta === undefined || pendente.criadoEm > etiqueta.criadoEm);
  const foto = useUrlObjeto(mostrarPendente ? pendente.fotos[0] : undefined);
  const png = useUrlObjeto(mostrarPendente ? pendente.qrPng : etiqueta?.png.size ? etiqueta.png : undefined);

  if (!etiqueta && !pendente) {
    return (
      <section aria-label="Etiqueta" className="flex flex-col items-center gap-3 rounded-3xl border border-dashed border-slate-300 bg-white/60 p-8 text-center text-slate-500">
        <IconeQR className="size-10 text-slate-400" />
        <p className="text-sm">A etiqueta com QR Code aparece aqui depois de salvar.</p>
      </section>
    );
  }

  const titulo = mostrarPendente ? pendente.rascunho.nome : etiqueta!.nome;
  const sku = mostrarPendente ? pendente.rascunho.sku : etiqueta!.sku;
  const aba = abaDe(mostrarPendente ? pendente.rascunho.categoria : etiqueta!.categoria);

  return (
    <section aria-label="Etiqueta" className="space-y-4 rounded-3xl border border-slate-200 bg-white p-4 shadow-sm sm:p-5">
      <header className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-xs font-medium tracking-wide text-marca-700 uppercase">{aba}</p>
          <h2 className="truncate text-lg font-semibold">{titulo}</h2>
          <p className="text-sm text-slate-500">SKU {sku}</p>
        </div>
        <span
          role="status"
          className={`shrink-0 rounded-full px-2.5 py-1 text-xs font-semibold ${mostrarPendente ? "bg-amber-100 text-amber-800" : "bg-emerald-100 text-emerald-800"}`}
        >
          {mostrarPendente ? "Na fila" : "Na planilha"}
        </span>
      </header>

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-1 xl:grid-cols-2">
        {mostrarPendente && (
          <figure className="overflow-hidden rounded-2xl border border-slate-200 bg-slate-50">
            {foto && <img src={foto} alt="1ª foto" className="aspect-square w-full object-cover" />}
            <figcaption className="px-2 py-1.5 text-xs text-slate-500">1ª foto</figcaption>
          </figure>
        )}
        <figure className={`area-impressao overflow-hidden rounded-2xl border border-slate-200 bg-white ${mostrarPendente ? "" : "col-span-2 lg:col-span-1 xl:col-span-2"}`}>
          {png ? (
            <img src={png} alt={`Etiqueta com QR Code de ${titulo}`} className="w-full" />
          ) : (
            <div className="flex aspect-square flex-col items-center justify-center gap-2 p-4 text-center text-sm text-slate-500">
              <IconeQR className="size-8 text-slate-400" />
              QR Code é gerado ao sincronizar
            </div>
          )}
        </figure>
      </div>

      {png && (
        <div className="flex flex-wrap gap-2">
          <button type="button" onClick={() => window.print()} className="alvo-toque inline-flex items-center gap-2 rounded-xl bg-slate-900 px-4 py-2 text-sm font-semibold text-white hover:bg-slate-700">
            <IconeImprimir className="size-4" /> Imprimir etiqueta
          </button>
          <a href={png} download={`etiqueta-${sku}.png`} className="alvo-toque inline-flex items-center rounded-xl border border-slate-300 px-4 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50">
            Baixar PNG
          </a>
        </div>
      )}
    </section>
  );
}
