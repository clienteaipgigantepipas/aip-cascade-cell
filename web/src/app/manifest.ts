import type { MetadataRoute } from "next";

import { NOME_LOJA } from "@/lib/config";

export default function manifest(): MetadataRoute.Manifest {
  return {
    name: `${NOME_LOJA} · Balcão`,
    short_name: "Balcão",
    description: "Captura de acessórios e OS com foto e QR Code, offline-first.",
    start_url: "/",
    scope: "/",
    display: "standalone",
    orientation: "portrait",
    background_color: "#f1f5f9",
    theme_color: "#0e7490",
    lang: "pt-BR",
    icons: [
      { src: "/icons/icone-192.png", sizes: "192x192", type: "image/png" },
      { src: "/icons/icone-512.png", sizes: "512x512", type: "image/png" },
      { src: "/icons/icone-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
    ],
  };
}
