// The share picture, public/share.png: what a shared link to any page of the site shows (src/head.mjs names it). It has
// the name, Home's headline and the busy console, in the product pages' look (src/styles/product.css). It is drawn from
// the committed screenshot and the font the site serves, never the system's, so it comes out the same on Linux and a Mac.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Browser } from "playwright";
import { sharePicture } from "../src/head.mjs";
import { pitch, title } from "../src/home.ts";

const SITE = join(import.meta.dirname, "..");
const CONSOLE = "src/assets/shots/console-busy.png";
const FONT = "node_modules/@fontsource-variable/archivo/files/archivo-latin-wdth-normal.woff2";

const data = (type: string, path: string) => `data:${type};base64,${readFileSync(join(SITE, path)).toString("base64")}`;

// A chat shows the card about 400 pixels wide, a third of its size: the words are large, and the console is there to be
// recognised, not read.
const html = () => `<!doctype html>
<style>
  @font-face {
    font-family: Archivo;
    font-weight: 100 900;
    font-stretch: 62% 125%;
    src: url("${data("font/woff2", FONT)}") format("woff2");
  }
  body {
    margin: 0;
    padding: 40px 56px 0;
    overflow: hidden;
    background: #2340c4;
    color: #fff;
    font-family: Archivo;
  }
  p {
    margin: 0;
    color: #ffb629;
    font-size: 42px;
    font-stretch: 115%;
    font-weight: 750;
    line-height: 1;
  }
  h1 {
    margin: 18px 0 32px;
    font-size: 88px;
    font-stretch: 78%;
    font-weight: 750;
    letter-spacing: -0.012em;
    line-height: 0.96;
    text-wrap: balance;
  }
  img {
    display: block;
    width: 1088px;
    border-radius: 12px;
    box-shadow: 0 0 0 2px #c3cbf0;
  }
</style>
<p>${title}</p>
<h1>${pitch}</h1>
<img src="${data("image/png", CONSOLE)}">`;

export async function shootShare(browser: Browser): Promise<void> {
  const { width, height } = sharePicture;
  const page = await browser.newPage({ viewport: { width, height } });
  try {
    await page.setContent(html());
    // Both throw when the file can't be used, rather than leave the system's font or a gap in the picture.
    await page.evaluate(async () => {
      await Promise.all([...document.fonts].map((font) => font.load()));
      await document.querySelector("img")!.decode();
    });
    await page.screenshot({ path: join(SITE, "public/share.png") });
  } finally {
    await page.close();
  }
}
