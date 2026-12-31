import type { SVGProps } from "react";

type P = SVGProps<SVGSVGElement>;

const base = (p: P) => ({
  width: 24,
  height: 24,
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.8,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  "aria-hidden": true,
  ...p,
});

export const IconeCamera = (p: P) => (
  <svg {...base(p)}>
    <path d="M4 8h3l1.5-2h7L17 8h3a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1Z" />
    <circle cx="12" cy="13" r="3.5" />
  </svg>
);

export const IconeFones = (p: P) => (
  <svg {...base(p)}>
    <path d="M4 15v-3a8 8 0 0 1 16 0v3" />
    <rect x="3" y="14" width="4" height="6" rx="1.5" />
    <rect x="17" y="14" width="4" height="6" rx="1.5" />
  </svg>
);

export const IconeTomada = (p: P) => (
  <svg {...base(p)}>
    <path d="M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0V8ZM12 17v4" />
  </svg>
);

export const IconeWireless = (p: P) => (
  <svg {...base(p)}>
    <ellipse cx="12" cy="17" rx="8" ry="3" />
    <path d="M8.5 9.5a5 5 0 0 1 7 0M6 7a8.5 8.5 0 0 1 12 0M11 12a1.5 1.5 0 0 1 2 0" />
  </svg>
);

export const IconeEscudo = (p: P) => (
  <svg {...base(p)}>
    <path d="M12 3 5 6v5c0 4.5 3 8 7 10 4-2 7-5.5 7-10V6l-7-3Z" />
    <path d="m9 12 2 2 4-4" />
  </svg>
);

export const IconeAdaptador = (p: P) => (
  <svg {...base(p)}>
    <rect x="3" y="9" width="7" height="6" rx="1" />
    <path d="M10 12h4M14 10h5a2 2 0 0 1 0 4h-5v-4ZM6 9V6M7.5 9V6" />
  </svg>
);

export const IconeEstrela = (p: P) => (
  <svg {...base(p)}>
    <path d="m12 3 2.6 5.6 6 .7-4.5 4.1 1.2 6L12 16.5 6.7 19.4l1.2-6L3.4 9.3l6-.7L12 3Z" />
  </svg>
);

export const IconeChave = (p: P) => (
  <svg {...base(p)}>
    <path d="M14.5 6.5a4 4 0 0 0 5 5L12 19a2.1 2.1 0 0 1-3-3l7.5-7.5a4 4 0 0 0-2-2Z" />
    <path d="m6 6 3 3M4 8l2-4 4 2" />
  </svg>
);

export const IconeQR = (p: P) => (
  <svg {...base(p)}>
    <rect x="3" y="3" width="7" height="7" rx="1" />
    <rect x="14" y="3" width="7" height="7" rx="1" />
    <rect x="3" y="14" width="7" height="7" rx="1" />
    <path d="M14 14h3v3h-3zM20 14v.01M14 20h.01M17 20h4v-3" />
  </svg>
);

export const IconeNuvem = (p: P) => (
  <svg {...base(p)}>
    <path d="M7 18a4 4 0 0 1-.6-8A6 6 0 0 1 18 9a4.5 4.5 0 0 1-.5 9H7Z" />
  </svg>
);

export const IconeSemNuvem = (p: P) => (
  <svg {...base(p)}>
    <path d="M7 18a4 4 0 0 1-.6-8A6 6 0 0 1 9 5.8M14 5.2A6 6 0 0 1 18 9a4.5 4.5 0 0 1 2.5 7.8M3 3l18 18" />
  </svg>
);

export const IconeFila = (p: P) => (
  <svg {...base(p)}>
    <path d="M4 6h16M4 12h16M4 18h10" />
  </svg>
);

export const IconeX = (p: P) => (
  <svg {...base(p)}>
    <path d="M6 6l12 12M18 6 6 18" />
  </svg>
);

export const IconeImprimir = (p: P) => (
  <svg {...base(p)}>
    <path d="M7 9V3h10v6M7 17H5a2 2 0 0 1-2-2v-4a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2h-2M7 14h10v7H7z" />
  </svg>
);

export const ICONE_CATEGORIA: Record<string, (p: P) => React.JSX.Element> = {
  fones: IconeFones,
  carregadores_fontes: IconeTomada,
  carregadores_wireless: IconeWireless,
  capas_protecao: IconeEscudo,
  adaptadores: IconeAdaptador,
  acessorios_gerais: IconeEstrela,
  assistencia_tecnica: IconeChave,
};
