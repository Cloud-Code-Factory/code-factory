// The installed console's splash screen (ADR 0008): the app icon's robot on flat navy, from the tap on the icon until
// the console is ready. It has two halves that show the same picture. iPhone and iPad show a launch image, a PNG for
// each screen size, until the page's first paint; make launch-images draws them (launchImages.ts) into public/icons.
// From then on the page shows splash(), which is in index.html, so it needs no script; App.tsx takes it down.
// Both are made from here and from packaging/AppIcon.svg, so they can't drift apart.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { HtmlTagDescriptor, Plugin } from "vite";

export const NAVY = "#141c2b";
// The robot's size, in CSS pixels, on every screen.
export const ROBOT = 160;

export interface LaunchImage {
  file: string;
  media: string;
  width: number; // in pixels, as the screen is turned
  height: number;
  scale: number;
}

// The screens of every iPhone and iPad that runs iOS or iPadOS 16.4 or later (the first with push notifications for an
// installed console): portrait width and height in CSS pixels, then pixels per CSS pixel. iOS takes an image only when
// it fits the screen exactly, so a new size needs a line here, then make launch-images. Checked in December 2026 against
// Xcode 27.3's device types (xcrun simctl list devicetypes -j; each one's capabilities.plist has its screen) and
// ios-resolution.com. The mini iPhones and the 8 Plus draw at the size here and scale it to their panel.
const IPHONES: [number, number, number][] = [
  [375, 667, 2], // 8, SE (2nd and 3rd generation)
  [414, 736, 3], // 8 Plus
  [375, 812, 3], // X, XS, 11 Pro, 12 mini, 13 mini
  [414, 896, 2], // XR, 11
  [414, 896, 3], // XS Max, 11 Pro Max
  [390, 844, 3], // 12, 12 Pro, 13, 13 Pro, 14, 16e, 17e
  [428, 926, 3], // 12 Pro Max, 13 Pro Max, 14 Plus
  [393, 852, 3], // 14 Pro, 15, 15 Pro, 16
  [430, 932, 3], // 14 Pro Max, 15 Plus, 15 Pro Max, 16 Plus
  [402, 874, 3], // 16 Pro, 17, 17 Pro, 18 Pro
  [440, 956, 3], // 16 Pro Max, 17 Pro Max, 18 Pro Max
  [420, 912, 3], // Air
  [466, 678, 3], // Duo, closed
];
// The Duo's open screen is mounted sideways (its nativeOrientation in Xcode is 270), so it can launch either way up. The
// two sources disagree on its size, so both are here; the device takes the one that fits.
const DUO_OPEN: [number, number, number][] = [
  [626, 890, 3], // ios-resolution.com
  [669, 951, 3], // Xcode
];
const IPADS: [number, number, number][] = [
  [768, 1024, 2], // iPad (5th and 6th generation), mini (5th generation)
  [744, 1133, 2], // mini (6th generation, A17 Pro)
  [756, 1158, 2], // mini (A20 Pro)
  [810, 1080, 2], // iPad (7th to 9th generation)
  [820, 1180, 2], // iPad (10th generation, A16), Air (4th and 5th generation), Air 11-inch
  [834, 1112, 2], // Air (3rd generation), Pro 10.5-inch
  [834, 1194, 2], // Pro 11-inch (1st to 4th generation)
  [834, 1210, 2], // Pro 11-inch (M4, M5)
  [1024, 1366, 2], // Pro 12.9-inch, Air 13-inch
  [1032, 1376, 2], // Pro 13-inch (M4, M5)
];

function launchImage([w, h, scale]: [number, number, number], orientation: "portrait" | "landscape"): LaunchImage {
  const [width, height] = orientation === "portrait" ? [w * scale, h * scale] : [h * scale, w * scale];
  return {
    file: `launch-${width}x${height}.png`,
    // device-width and device-height are the portrait ones on iOS, however the device is turned.
    media:
      `screen and (device-width: ${w}px) and (device-height: ${h}px) and ` +
      `(-webkit-device-pixel-ratio: ${scale}) and (orientation: ${orientation})`,
    width,
    height,
    scale,
  };
}

// iPhones launch in portrait; iPads and an open Duo either way up.
export const launchImages: LaunchImage[] = [
  ...IPHONES.map((s) => launchImage(s, "portrait")),
  ...[...DUO_OPEN, ...IPADS].flatMap((s) => [launchImage(s, "portrait"), launchImage(s, "landscape")]),
];

// robot is the app icon without its plate (the gradient square behind the robot), as an SVG cropped to a square with
// the robot in its middle. Its gradients' ids are renamed, as the page has ids of its own.
export function robot(attrs: string): string {
  const icon = readFileSync(join(import.meta.dirname, "../packaging/AppIcon.svg"), "utf8");
  const plate = /<rect [^>]*fill="url\(#plate\)"\/>/;
  const inside = /<svg[^>]*>([\s\S]*)<\/svg>/.exec(icon)?.[1];
  if (!inside || !plate.test(inside)) throw new Error("packaging/AppIcon.svg has no plate to take the robot off");
  const drawing = inside
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(plate, "")
    .replace(/<linearGradient id="plate"[\s\S]*?<\/linearGradient>/, "")
    .replace(/id="/g, 'id="splash-')
    .replace(/url\(#/g, "url(#splash-")
    .replace(/>\s+</g, "><")
    .trim();
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="102 62 820 820" ${attrs}>${drawing}</svg>`;
}

// The page's half shows only in the installed app; in a browser tab it is never drawn. While it's there the page's
// canvas is navy too, for the strip above the window on an iPhone or iPad (the status bar's).
// The robot is in the middle of the window, except on an iPhone or iPad, where it's in the middle of the screen, as in
// the launch image: the window there ends at the screen's bottom but starts below the status bar, so half the screen's
// height up from its bottom is the middle. min-height leaves out an iPad's window that isn't the whole screen.
const STYLE = `
#splash { display: none; }
@media (display-mode: standalone) {
  html:has(#splash) { background: ${NAVY}; }
  #splash { display: block; position: fixed; inset: 0; z-index: 1000; background: ${NAVY}; }
  #splash svg {
    position: absolute;
    left: calc(50% - ${ROBOT / 2}px);
    bottom: calc(var(--screen-height, 100%) / 2 - ${ROBOT / 2}px);
  }
}
${launchImages
  .map(({ media, height, scale }) => {
    const h = height / scale;
    return `@media ${media} and (min-height: ${h - 80}px) { #splash { --screen-height: ${h}px; } }`;
  })
  .join("\n")}
`;

// splash puts the launch images' links and the page's half into index.html, in the build and in npm run dev.
export function splash(): Plugin {
  return {
    name: "code-factory-splash",
    // The console's page alone: the wall display has no splash screen.
    transformIndexHtml: (_, { path }): HtmlTagDescriptor[] => path !== "/index.html" ? [] : [
      ...launchImages.map(
        (i): HtmlTagDescriptor => ({
          tag: "link",
          attrs: { rel: "apple-touch-startup-image", media: i.media, href: `/icons/${i.file}` },
          injectTo: "head",
        }),
      ),
      { tag: "style", children: STYLE, injectTo: "head" },
      {
        tag: "div",
        // Hidden from screen readers: the page's own Loading… is their half.
        attrs: { id: "splash", "aria-hidden": "true" },
        children: robot(`width="${ROBOT}" height="${ROBOT}"`),
        injectTo: "body-prepend",
      },
    ],
  };
}
