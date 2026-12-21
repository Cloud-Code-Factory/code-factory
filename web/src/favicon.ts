import { useEffect } from "react";

// The tab's icon: 🤖, with an amber dot in the bottom-right corner while something needs you. Both are SVG data
// URIs, which the server's Content-Security-Policy allows (img-src 'self' data:). index.html carries PLAIN_ICON so
// the tab shows it before the app loads; a test keeps the two the same.
const robot = "<text y='.9em' font-size='90'>🤖</text>";
const svg = (body: string) =>
  `data:image/svg+xml,${encodeURIComponent(`<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100'>${body}</svg>`)}`;

export const PLAIN_ICON = svg(robot);
// The dot is about a third of the icon wide, outlined in white and dark so it shows on light and dark tab bars.
export const DOTTED_ICON = svg(
  `${robot}<circle cx='80' cy='80' r='17' fill='#f5a623' stroke='#1a1a1a' stroke-width='4'/>` +
    `<circle cx='80' cy='80' r='21' fill='none' stroke='#ffffff' stroke-width='3'/>`,
);

// useFavicon shows the dotted icon while dotted, the plain one otherwise, changing the link only when the answer
// changes.
export function useFavicon(dotted: boolean) {
  useEffect(() => {
    let link = document.head.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (!link) {
      link = document.createElement("link");
      link.rel = "icon";
      document.head.appendChild(link);
    }
    const href = dotted ? DOTTED_ICON : PLAIN_ICON;
    if (link.getAttribute("href") !== href) link.setAttribute("href", href);
  }, [dotted]);
}
