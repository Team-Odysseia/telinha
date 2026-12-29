/** Instalador mais recente do Windows (repo público de releases; o CI publica a cada merge na main). */
export const WINDOWS_INSTALLER_URL =
  "https://github.com/Team-Odysseia/telinha-releases/releases/latest/download/Telinha-setup.exe";

export type DesktopOS = "windows" | "mac" | "other";

/** Sistema de quem abriu a página, pelo user agent (só para escolher o que mostrar primeiro). */
export function detectOS(userAgent: string): DesktopOS {
  if (/Windows/i.test(userAgent)) return "windows";
  if (/Macintosh|Mac OS X/i.test(userAgent) && !/iPhone|iPad/i.test(userAgent)) return "mac";
  return "other";
}
