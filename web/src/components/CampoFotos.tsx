"use client";

import { useRef, useState, type DragEvent } from "react";

import { LIMITES } from "@/lib/contracts/catalogo";
import { FotoInvalida, prepararFoto, type Codificador } from "@/lib/imagem";

import { IconeCamera, IconeX } from "./icones";
import { useUrlObjeto } from "./useUrlObjeto";

interface Props {
  fotos: Blob[];
  aoMudar: (fotos: Blob[]) => void;
  erro?: string | undefined;
  codificador?: Codificador;
  /** id of the hidden camera input, so the mobile action bar can open it */
  idCamera?: string;
}

function Miniatura({ foto, indice, aoRemover }: { foto: Blob; indice: number; aoRemover: () => void }) {
  const url = useUrlObjeto(foto);
  return (
    <li className="relative aspect-square overflow-hidden rounded-xl border border-slate-200 bg-slate-100">
      {url && <img src={url} alt={`Foto ${indice + 1}`} className="size-full object-cover" />}
      {indice === 0 && (
        <span className="absolute bottom-1 left-1 rounded-md bg-marca-700/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">QR</span>
      )}
      <button
        type="button"
        onClick={aoRemover}
        aria-label={`Remover foto ${indice + 1}`}
        className="alvo-toque absolute top-0 right-0 flex items-start justify-end p-1 text-white"
      >
        <span className="rounded-full bg-slate-900/70 p-1">
          <IconeX className="size-4" />
        </span>
      </button>
    </li>
  );
}

/** Up to 3 photos. The 1st one becomes the QR label. Camera on phones, drag-and-drop on desktop. */
export default function CampoFotos({ fotos, aoMudar, erro, codificador, idCamera = "camera-captura" }: Props) {
  const camera = useRef<HTMLInputElement>(null);
  const arquivo = useRef<HTMLInputElement>(null);
  const [problema, setProblema] = useState("");
  const [processando, setProcessando] = useState(false);
  const [arrastando, setArrastando] = useState(false);
  const cheio = fotos.length >= LIMITES.fotosMax;

  async function adicionar(lista: FileList | File[] | null) {
    if (!lista || lista.length === 0) return;
    setProblema("");
    setProcessando(true);
    const novas: Blob[] = [];
    try {
      for (const f of Array.from(lista).slice(0, LIMITES.fotosMax - fotos.length)) {
        novas.push(await prepararFoto(f, codificador));
      }
    } catch (e) {
      if (e instanceof FotoInvalida) setProblema(e.message);
      else {
        const detalhe = e instanceof Error && e.message ? ` Detalhe: ${e.message}` : "";
        setProblema(`Não foi possível ler a foto. Tente "Escolher arquivo" ou outro navegador (Chrome).${detalhe}`);
      }
    } finally {
      setProcessando(false);
      if (novas.length > 0) aoMudar([...fotos, ...novas]);
      if (camera.current) camera.current.value = "";
      if (arquivo.current) arquivo.current.value = "";
    }
  }

  function soltar(e: DragEvent) {
    e.preventDefault();
    setArrastando(false);
    void adicionar(e.dataTransfer.files);
  }

  const mensagem = problema || erro;

  return (
    <fieldset className="space-y-3" aria-describedby={mensagem ? "erro-fotos" : undefined}>
      <legend className="text-sm font-semibold text-slate-800">
        Fotos <span className="font-normal text-slate-500">({fotos.length}/{LIMITES.fotosMax}, a 1ª vai na etiqueta)</span>
      </legend>

      <input
        ref={camera}
        id={idCamera}
        type="file"
        accept="image/jpeg,image/png"
        capture="environment"
        className="sr-only"
        tabIndex={-1}
        aria-label="Tirar foto com a câmera"
        onChange={(e) => void adicionar(e.target.files)}
      />
      <input
        ref={arquivo}
        type="file"
        accept="image/jpeg,image/png"
        multiple
        className="sr-only"
        tabIndex={-1}
        aria-label="Escolher foto do computador"
        onChange={(e) => void adicionar(e.target.files)}
      />

      <ul className="grid grid-cols-3 gap-2 sm:gap-3">
        {fotos.map((f, i) => (
          <Miniatura key={i} foto={f} indice={i} aoRemover={() => aoMudar(fotos.filter((_, j) => j !== i))} />
        ))}
        {!cheio && (
          <li className={fotos.length === 0 ? "col-span-3" : "col-span-3 sm:col-span-1 sm:aspect-square"}>
            <button
              type="button"
              disabled={processando}
              onClick={() => camera.current?.click()}
              className="alvo-toque flex size-full min-h-24 items-center justify-center gap-3 rounded-xl border-2 border-dashed border-marca-500 bg-marca-50 px-4 py-4 font-semibold text-marca-700 transition hover:bg-marca-100 disabled:opacity-60 sm:flex-col sm:gap-1 lg:hidden"
            >
              <IconeCamera className="size-8" />
              {processando ? "Processando..." : fotos.length === 0 ? "Fotografar" : "Mais uma foto"}
            </button>
            <div
              onDragOver={(e) => {
                e.preventDefault();
                setArrastando(true);
              }}
              onDragLeave={() => setArrastando(false)}
              onDrop={soltar}
              data-testid="area-soltar"
              className={`hidden size-full min-h-32 flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed p-3 text-center text-sm transition lg:flex ${
                arrastando ? "border-marca-600 bg-marca-100" : "border-slate-300 bg-white"
              }`}
            >
              <IconeCamera className="size-7 text-marca-700" />
              <span className="text-slate-600">{processando ? "Processando..." : "Arraste a foto aqui"}</span>
              <button
                type="button"
                onClick={() => arquivo.current?.click()}
                className="alvo-toque rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-semibold text-white hover:bg-slate-700"
              >
                Escolher arquivo
              </button>
            </div>
          </li>
        )}
      </ul>
      {mensagem && (
        <p id="erro-fotos" role="alert" className="text-sm text-rose-600">
          {mensagem}
        </p>
      )}
    </fieldset>
  );
}
