import type { Metadata, Viewport } from "next";
import localFont from "next/font/local";
import type { ReactNode } from "react";

import { NOME_LOJA } from "@/lib/config";

import "./globals.css";

const geist = localFont({
  src: [
    { path: "./fonts/Geist-Regular.ttf", weight: "400", style: "normal" },
    { path: "./fonts/Geist-Medium.ttf", weight: "500", style: "normal" },
    { path: "./fonts/Geist-SemiBold.ttf", weight: "600", style: "normal" },
    { path: "./fonts/Geist-Bold.ttf", weight: "700", style: "normal" },
  ],
  variable: "--fonte-geist",
  display: "swap",
});

export const metadata: Metadata = {
  title: `${NOME_LOJA} · Balcão`,
  description: "Captura de acessórios e ordens de serviço com foto e QR Code, funciona offline.",
  applicationName: NOME_LOJA,
  manifest: "/manifest.webmanifest",
  appleWebApp: { capable: true, title: NOME_LOJA, statusBarStyle: "default" },
  icons: { icon: "/icons/icone-192.png", apple: "/icons/icone-192.png" },
  formatDetection: { telephone: false },
};

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  viewportFit: "cover",
  themeColor: "#0e7490",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="pt-BR" className={geist.variable}>
      <body className="font-sans">{children}</body>
    </html>
  );
}
