// /fonts/licences.txt: the licences of the fonts Home serves (SIL Open Font License), which asks that its text and the
// copyright go wherever the fonts do.
import type { APIRoute } from "astro";
import archivo from "../../../node_modules/@fontsource-variable/archivo/LICENSE?raw";
import redHatMono from "../../../node_modules/@fontsource/red-hat-mono/LICENSE?raw";

export const GET: APIRoute = () =>
  new Response(`Archivo\n\n${archivo.trim()}\n\n\nRed Hat Mono\n\n${redHatMono.trim()}\n`, {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
