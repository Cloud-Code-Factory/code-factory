# The terminal's icon font

`CodeFactorySymbols.woff2` is the full Symbols Nerd Font Mono, its icons fitted to a terminal's cell. `symbols.css` gives
it to the live terminal.

- **Version**: Nerd Fonts 3.5.1.
- **Source**: `SymbolsNerdFontMono-Regular.ttf` (SHA-256
  `fe471e538392f51910faab985fa8e192a39dd3426125edd15b71b3680df0e749`) in `NerdFontsSymbolsOnly.zip` from
  <https://github.com/ryanoasis/nerd-fonts/releases/tag/v3.5.1>.
- **Changes**: `fit.py` fits the icons and renames the font (it says why), and leaves none out. Made with
  `pip install fonttools==4.60.1 brotli==1.2.1`, then
  `python3 fit.py SymbolsNerdFontMono-Regular.ttf CodeFactorySymbols.woff2`.
- **Licences**: those of Nerd Fonts and of each icon set are in `web/public/assets/symbols-nerd-font-3.5.1-licenses.txt`, which
  ships with the console, at `/assets/symbols-nerd-font-3.5.1-licenses.txt`.

To update it, make the font again from the new release, update the licences and this file, with the new version in the
licences' name (browsers keep a file under `/assets/` for a year), and check that its icons are
still in the `unicode-range` of `symbols.css`.
