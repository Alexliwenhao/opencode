"""Prepare TrueType fonts for Windows 7 GDI+ from the upstream desktop fonts.

Windows 7's GDI+ (Gdiplus.dll 6.1) cannot load CFF/PostScript-outline OpenType
fonts into a private font collection (GdipPrivateAddFontFile fails), so
upstream's CommitMono-*.otf silently fell back to a proportional system font on
Windows 7. Converting the cubic CFF outlines to quadratic TrueType `glyf`
outlines produces .ttf files that GDI+ 6.1 loads on Windows 7 while keeping the
exact upstream glyph shapes and metrics. (InterVariable.ttf is already TrueType
and loads on Windows 7, including its Bold style.)

Usage (from packages/win7):
    python scripts/make_win7_ttf_fonts.py

Requires fontTools and cu2qu (pip install fonttools cu2qu).
"""
import os
import sys

from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont, newTable

ASSET_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "assets", "desktop")
FONTS = [
    ("CommitMono-400-Regular.otf", "CommitMono-400-Regular.ttf"),
    ("CommitMono-700-Regular.otf", "CommitMono-700-Regular.ttf"),
]


def glyphs_to_quadratic(glyphs, max_err=1.0):
    quad = {}
    for name in glyphs.keys():
        glyph = glyphs[name]
        pen = TTGlyphPen(glyphs)
        glyph.draw(Cu2QuPen(pen, max_err, reverse_direction=True))
        quad[name] = pen.glyph()
    return quad


def otf_to_ttf(font: TTFont, max_err: float = 1.0) -> None:
    assert font.sfntVersion == "OTTO", "expected a CFF OpenType font"
    assert "CFF " in font
    order = font.getGlyphOrder()
    font["loca"] = newTable("loca")
    glyf = font["glyf"] = newTable("glyf")
    glyf.glyphOrder = order
    glyf.glyphs = glyphs_to_quadratic(font.getGlyphSet(), max_err=max_err)
    del font["CFF "]
    if "VORG" in font:
        del font["VORG"]
    glyf.compile(font)

    maxp = font["maxp"] = newTable("maxp")
    maxp.tableVersion = 0x00010000
    maxp.maxZones = 1
    maxp.maxTwilightPoints = 0
    maxp.maxStorage = 0
    maxp.maxFunctionDefs = 0
    maxp.maxInstructionDefs = 0
    maxp.maxStackElements = 0
    maxp.maxSizeOfInstructions = 0
    maxp.maxComponentElements = max(
        len(getattr(g, "components", []) or []) for g in glyf.glyphs.values()
    )
    maxp.compile(font)

    post = font["post"]
    post.formatType = 2.0
    post.extraNames = []
    post.mapping = {}
    post.glyphOrder = order
    font.sfntVersion = "\000\001\000\000"


def main() -> int:
    for src, dst in FONTS:
        src_path = os.path.abspath(os.path.join(ASSET_DIR, src))
        dst_path = os.path.abspath(os.path.join(ASSET_DIR, dst))
        font = TTFont(src_path)
        family = font["name"].getDebugName(1)
        otf_to_ttf(font)
        font.save(dst_path)
        check = TTFont(dst_path)
        ok = "glyf" in check and "CFF " not in check and check.sfntVersion == "\000\001\000\000"
        print(f"{src} -> {dst}: family={family!r} glyphs={len(check.getGlyphOrder())} ok={ok}")
        if not ok:
            return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
