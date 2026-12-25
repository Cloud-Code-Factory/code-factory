package server

import (
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"rsc.io/qr"
)

// remoteLinkPage is GET /remote-link on the loopback listener only (the remote guard refuses it): the remote links,
// each with its QR code for a tablet's camera: the LAN level's with the remote token in its fragment, the Internet
// level's with none (a passkey signs in there). With both levels on it shows both. It is a page of its own, outside
// the API: the loopback Guard asks for the local token in its query (the console's Remote chip links to it with it), and
// only a browser's navigation to it gets it (Sec-Fetch-Dest: document, which a script can't set), so the page's
// scripts never see the remote token. 404 while remote access is off. It links the console's built stylesheet, so it
// goes light or dark with the console; its QR codes stay black on a white box in both.
func (s *Server) remoteLinkPage(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Dest") != "document" {
		httpError(w, http.StatusForbidden, "open the remote link in the browser, from the console's Remote chip")
		return
	}
	if s.remoteLevel() == "" || s.RemoteLinks == nil {
		httpError(w, http.StatusNotFound, "remote access is off: turn it on from the menu bar's Remote access, or in the config file")
		return
	}
	links, err := s.RemoteLinks()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body strings.Builder
	for _, l := range links {
		svg, err := qrSVG(l.URL, "QR code of the remote link")
		if err != nil {
			httpError(w, http.StatusInternalServerError, err.Error())
			return
		}
		where := "on the same network"
		signIn := "It sends the remote token unencrypted, so it is for a network you trust. Anyone with the link can " +
			"use the console: to sign every device out, run <code>code-factory remote rotate</code>."
		switch l.Level {
		case config.LevelInternet:
			where = "anywhere, through your router's port"
			signIn = "It signs in with a passkey: add one with Add a passkey in the console, then approve it from the " +
				"menu bar's Passkeys or with <code>code-factory remote approve</code>."
		case config.LevelRelay:
			where = "anywhere, through Code Factory's relay"
			signIn = "The relay passes the connection on without reading it: it is encrypted to the Mac."
		}
		if len(links) > 1 {
			fmt.Fprintf(&body, "<h2>The %s link</h2>\n", html.EscapeString(l.Level))
		}
		fmt.Fprintf(&body, `<p>Scan this with a tablet or phone %s, or open the link on it. %s</p>
<div class="qr" style="width: 16rem; background: #fff; padding: 1rem">%s</div>
<p class="link" style="word-break: break-all"><a href="%s">%s</a></p>
`, where, signIn, svg, html.EscapeString(l.URL), html.EscapeString(l.URL))
	}
	s.linkPage(w, "Code Factory: remote link", "Remote access is on: "+html.EscapeString(s.remoteLevel()), body.String())
}

// linkPage answers with a link page (the remote link's, the display link's): title and heading as HTML, then body. It
// links the console's built stylesheet.
func (s *Server) linkPage(w http.ResponseWriter, title, heading, body string) {
	var style string
	if href := s.consoleStylesheet(); href != "" {
		style = fmt.Sprintf(`<link rel="stylesheet" href="%s">`+"\n", html.EscapeString(href))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>%s</title>
%s<body class="remote-link" style="max-width: 32rem; margin: 2rem auto; padding: 0 1rem">
<h1>%s</h1>
%s</body>`, title, style, heading, body)
}

var stylesheetHref = regexp.MustCompile(`<link\b[^>]*\brel="stylesheet"[^>]*\bhref="/assets/([^"]+\.css)"`)

// consoleStylesheet is the path of the console's built stylesheet, the one the built index.html links (its name is
// Vite's, hashed), so the remote link page and the passkey pages take the console's light and dark palette. "" when
// the page isn't built.
func (s *Server) consoleStylesheet() string {
	if s.page == nil {
		return ""
	}
	b, err := fs.ReadFile(s.page, "index.html")
	if err != nil {
		return ""
	}
	m := stylesheetHref.FindSubmatch(b)
	if m == nil || !assetName.Match(m[1]) {
		return ""
	}
	if _, err := fs.Stat(s.page, path.Join("assets", string(m[1]))); err != nil {
		return ""
	}
	return "/assets/" + string(m[1])
}

// qrSVG is text's QR code as an inline SVG named label, its modules black on white with the quiet zone round them.
func qrSVG(text, label string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4
	n := c.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="%s"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n, label, n, n)
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// QRText is text's QR code for a terminal: two rows of modules to a line, in half blocks, dark on light with the quiet
// zone round them (`code-factory remote enroll`).
func QRText(text string) (string, error) {
	c, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", err
	}
	const quiet = 2
	n := c.Size + 2*quiet
	dark := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y)
	}
	var b strings.Builder
	for y := 0; y < n; y += 2 {
		for x := range n {
			// Drawn light on the terminal's background: a block is a light module.
			top, bottom := !dark(x, y), y+1 < n && !dark(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}
