"use client";

import { useEffect, useState } from "react";

/** Object URL for a Blob, revoked when the Blob changes or the component leaves. */
export function useUrlObjeto(blob: Blob | null | undefined): string | undefined {
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    if (!blob) {
      setUrl(undefined);
      return;
    }
    const u = URL.createObjectURL(blob);
    setUrl(u);
    return () => URL.revokeObjectURL(u);
  }, [blob]);
  return url;
}
