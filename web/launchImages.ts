// make launch-images: the launch images an iPhone or iPad shows while the installed console opens, drawn from
// packaging/AppIcon.svg into public/icons/, one for each size in splash.ts. The PNGs are committed; neither the build
// nor CI runs this. It uses the site's sharp (site/node_modules), so the page needs no image tool of its own.
import { readdirSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { launchImages, NAVY, ROBOT, robot } from "./splash.ts";

const sharp = createRequire(join(import.meta.dirname, "../site/package.json"))("sharp");
const out = join(import.meta.dirname, "public/icons");

for (const f of readdirSync(out)) if (f.startsWith("launch-")) rmSync(join(out, f));
let total = 0;
for (const { file, width, height, scale } of launchImages) {
  const size = ROBOT * scale;
  const place = `x="${(width - size) / 2}" y="${(height - size) / 2}" width="${size}" height="${size}"`;
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}">` +
    `<rect width="100%" height="100%" fill="${NAVY}"/>${robot(place)}</svg>`;
  const info = await sharp(Buffer.from(svg)).png({ palette: true, colours: 128, effort: 10, compressionLevel: 9 }).toFile(join(out, file));
  total += info.size;
}
console.log(`${launchImages.length} launch images, ${Math.round(total / 1024)} KB`);
