"use client";

import { CATEGORIAS, type Categoria } from "@/lib/contracts/catalogo";

import { ICONE_CATEGORIA } from "./icones";

interface Props {
  valor: string;
  aoMudar: (slug: string) => void;
  /** the tabs this role can use (technicians only see the OS tab) */
  categorias?: readonly Categoria[];
}

/** The 7 tabs. Mobile: one swipeable row. Desktop: a grid; Alt+1..7 chooses. */
export default function SeletorCategoria({ valor, aoMudar, categorias = CATEGORIAS }: Props) {
  return (
    <div role="radiogroup" aria-label="Categoria" className="-mx-4 overflow-x-auto px-4 rolar-sem-barra lg:mx-0 lg:overflow-visible lg:px-0">
      <div className="flex w-max gap-2 lg:grid lg:w-full lg:grid-cols-4 xl:grid-cols-7">
        {categorias.map((c, i) => {
          const Icone = ICONE_CATEGORIA[c.slug];
          const ativo = c.slug === valor;
          return (
            <button
              key={c.slug}
              type="button"
              role="radio"
              aria-checked={ativo}
              aria-keyshortcuts={`Alt+${i + 1}`}
              onClick={() => aoMudar(c.slug)}
              className={`alvo-toque flex shrink-0 items-center gap-2 rounded-2xl border px-3.5 py-2.5 text-left text-sm font-medium transition lg:flex-col lg:items-start lg:gap-1.5 lg:px-3 lg:py-3 ${
                ativo
                  ? "border-marca-700 bg-marca-700 text-white shadow-md shadow-marca-900/20"
                  : "border-slate-200 bg-white text-slate-700 hover:border-marca-200 hover:bg-marca-50"
              }`}
            >
              {Icone && <Icone className={`size-5 shrink-0 ${ativo ? "text-white" : "text-marca-700"}`} />}
              <span className="whitespace-nowrap lg:whitespace-normal lg:leading-tight">{c.aba}</span>
              <kbd className={`hidden text-[10px] font-normal lg:inline ${ativo ? "text-marca-100" : "text-slate-400"}`}>Alt+{i + 1}</kbd>
            </button>
          );
        })}
      </div>
    </div>
  );
}
