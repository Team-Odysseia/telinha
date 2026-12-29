/** Instalador mais recente do Windows (releases do repositório; o CI publica a cada merge na main que mexa no app). */
export const WINDOWS_INSTALLER_URL =
  "https://github.com/Team-Odysseia/telinha/releases/latest/download/Telinha-setup.exe";

export type DesktopOS = "windows" | "mac" | "other";

/** Sistema de quem abriu a página, pelo user agent (só para escolher o que mostrar primeiro). */
export function detectOS(userAgent: string): DesktopOS {
  if (/Windows/i.test(userAgent)) return "windows";
  if (/Macintosh|Mac OS X/i.test(userAgent) && !/iPhone|iPad/i.test(userAgent)) return "mac";
  return "other";
}
