#!/usr/bin/env python3
"""Fits Symbols Nerd Font Mono's icons to a terminal's cell and writes it as WOFF2 (README.md says how to run it):

    python3 fit.py SymbolsNerdFontMono-Regular.ttf CodeFactorySymbols.woff2

The font as released draws each icon in a cell as wide as the font's size, and leaves fitting them to the terminal. The
page can't: a monospace font's cell is about 0.6 of its size, so the next cell's background would cut an icon short, and
a separator that leans on its cell's right edge would be drawn in the cell after it. So this does what Nerd Fonts' own
patched "Mono" fonts do: icons are made smaller to fit, and Powerline's separators narrower and as high as a line. Every
icon and its character stay. The font's name becomes the one the page uses, as it isn't the released font any more.
"""
import sys

from fontTools.misc.transform import Transform
from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont

NAME = "Code Factory Symbols"
CELL = 0.6  # a cell's width, of the font's size: that of Menlo, SF Mono and Roboto Mono, nearly
TOP, BOTTOM = 0.93, -0.24  # a line's top and bottom from the baseline, likewise
POWERLINE = range(0xE0A0, 0xE0A4)  # the branch, line number and lock: narrow enough already
SEPARATORS = range(0xE0B0, 0xE0D8)


def main(source, target):
    font = TTFont(source)
    em, ascent, descent = font["head"].unitsPerEm, font["hhea"].ascent, font["hhea"].descent
    cell, middle, line_middle = round(em * CELL), (ascent + descent) / 2, em * (TOP + BOTTOM) / 2
    char_of = {glyph: char for char, glyph in font.getBestCmap().items()}
    glyphs, glyf = font.getGlyphSet(), font["glyf"]
    new = {}
    for name in font.getGlyphOrder():
        char = char_of.get(name, 0)
        x, y = CELL, CELL
        if char in SEPARATORS:
            y = em * (TOP - BOTTOM) / (ascent - descent)
        elif char in POWERLINE:
            x, y = 1, 1
        fit = Transform().translate(cell / 2, line_middle).scale(x, y).translate(-em / 2, -middle)
        outline = DecomposingRecordingPen(glyphs)
        glyphs[name].draw(outline)
        pen = TTGlyphPen(None)
        outline.replay(TransformPen(pen, fit))
        new[name] = pen.glyph()
    for name, glyph in new.items():
        glyf[name] = glyph
        glyph.recalcBounds(glyf)
        font["hmtx"][name] = (cell, getattr(glyph, "xMin", 0))
    for table in ("fpgm", "prep", "cvt ", "gasp", "FFTM"):  # hints for the outlines as they were
        if table in font:
            del font[table]
    for record in font["name"].names:
        if record.nameID in (1, 4, 16):
            record.string = NAME
        elif record.nameID == 6:
            record.string = NAME.replace(" ", "")
    font["head"].modified = font["head"].created  # so the same source gives the same file
    font.recalcTimestamp = False
    font.flavor = "woff2"
    font.save(target)


main(*sys.argv[1:])
