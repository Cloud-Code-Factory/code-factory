import { useEffect } from "react";

// The tab's icon: 🤖, with the number of things in Needs you on an amber badge in the bottom-right corner while there
// are any. All are SVG data URIs, which the server's Content-Security-Policy allows (img-src 'self' data:). index.html
// carries PLAIN_ICON so the tab shows it before the app loads; a test keeps the two the same.
const robot = "<text y='.9em' font-size='90'>🤖</text>";
const svg = (body: string) =>
  `data:image/svg+xml,${encodeURIComponent(`<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100'>${body}</svg>`)}`;

export const PLAIN_ICON = svg(robot);

// countIcon is the icon while count things need you: plain at 0, the number to 9, then 9+. The badge is as big as it is
// so the number reads at 16 px, and outlined in dark then white so it shows on light and dark tab bars. textLength
// holds 9+ inside the badge whatever font the browser picks.
export function countIcon(count: number): string {
  if (count <= 0) return PLAIN_ICON;
  const many = count > 9;
  const width = many ? 80 : 58;
  const x = 97 - width;
  const badge = (attrs: string) => `<rect x='${x}' y='35' width='${width}' height='62' rx='22' ${attrs}/>`;
  return svg(
    robot +
      badge("fill='none' stroke='#ffffff' stroke-width='6'") +
      badge("fill='#f5a623' stroke='#1a1a1a' stroke-width='2'") +
      `<text x='${x + width / 2}' y='86' text-anchor='middle' font-family='Arial,Helvetica,sans-serif' font-weight='bold' ` +
      `font-size='56' fill='#1a1a1a'${many ? " textLength='62' lengthAdjust='spacingAndGlyphs'" : ""}>${many ? "9+" : count}</text>`,
  );
}

// useFavicon shows the icon for count, changing the link only when that icon changes.
export function useFavicon(count: number) {
  const href = countIcon(count);
  useEffect(() => {
    let link = document.head.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (!link) {
      link = document.createElement("link");
      link.rel = "icon";
      document.head.appendChild(link);
    }
    if (link.getAttribute("href") !== href) link.setAttribute("href", href);
  }, [href]);
}
