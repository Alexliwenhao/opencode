// Small C shim around the GDI+ flat API. Keeping this in C lets us pass the
// float coordinates that GDI+ expects directly, while the rest of the UI stays
// in pure Go. Only system DLLs that ship with Windows 7 are used.
#include "gp.h"
#include <objbase.h>
#include <gdiplus/gdiplus.h>
#include <gdiplus/gdiplusinit.h>
#include <gdiplus/gdiplusgpstubs.h>
#include <stdlib.h>
#include <string.h>

typedef struct GPFont {
  GpFont *font;
  GpFontFamily *family;
  float px;
  float pad_x;
  float pad_y;
} GPFont;

static ULONG_PTR g_token = 0;
static int g_started = 0;

// Process-private fonts loaded from files embedded in the executable
// (Inter / OpenMono taken from OpenCode's native desktop assets).
typedef struct GpRegFamily {
  WCHAR name[LF_FACESIZE];
  GpFontFamily *family;
} GpRegFamily;
static GpRegFamily g_reg_families[16];
static int g_reg_count = 0;
static GpFontCollection *g_private_collection = NULL;
static GpStringFormat *g_fmt_near = NULL;
static GpStringFormat *g_fmt_center = NULL;
static GpStringFormat *g_fmt_far = NULL;
static GpStringFormat *g_fmt_ellipsis = NULL;

int gp_startup(void) {
  if (g_started) return 1;
  GdiplusStartupInput input;
  input.GdiplusVersion = 1;
  input.DebugEventCallback = NULL;
  input.SuppressBackgroundThread = FALSE;
  input.SuppressExternalCodecs = FALSE;
  if (GdiplusStartup(&g_token, &input, NULL) != Ok) return 0;
  g_started = 1;

  const UINT flags = StringFormatFlagsNoWrap | StringFormatFlagsMeasureTrailingSpaces;
  GdipCreateStringFormat(flags, LANG_NEUTRAL, &g_fmt_near);
  GdipCreateStringFormat(flags, LANG_NEUTRAL, &g_fmt_center);
  GdipCreateStringFormat(flags, LANG_NEUTRAL, &g_fmt_far);
  GdipCreateStringFormat(flags, LANG_NEUTRAL, &g_fmt_ellipsis);
  GdipSetStringFormatAlign(g_fmt_near, StringAlignmentNear);
  GdipSetStringFormatAlign(g_fmt_center, StringAlignmentCenter);
  GdipSetStringFormatAlign(g_fmt_far, StringAlignmentFar);
  GdipSetStringFormatAlign(g_fmt_ellipsis, StringAlignmentNear);
  GdipSetStringFormatTrimming(g_fmt_ellipsis, StringTrimmingEllipsisCharacter);
  GdipSetStringFormatLineAlign(g_fmt_near, StringAlignmentNear);
  GdipSetStringFormatLineAlign(g_fmt_center, StringAlignmentNear);
  GdipSetStringFormatLineAlign(g_fmt_far, StringAlignmentNear);
  GdipSetStringFormatLineAlign(g_fmt_ellipsis, StringAlignmentNear);
  return 1;
}

void gp_shutdown(void) {
  if (!g_started) return;
  if (g_fmt_near) GdipDeleteStringFormat(g_fmt_near);
  if (g_fmt_center) GdipDeleteStringFormat(g_fmt_center);
  if (g_fmt_far) GdipDeleteStringFormat(g_fmt_far);
  if (g_fmt_ellipsis) GdipDeleteStringFormat(g_fmt_ellipsis);
  g_fmt_near = g_fmt_center = g_fmt_far = g_fmt_ellipsis = NULL;
  GdiplusShutdown(g_token);
  g_started = 0;
  g_token = 0;
}

void *gp_gfx_from_hdc(HDC hdc) {
  GpGraphics *g = NULL;
  if (GdipCreateFromHDC(hdc, &g) != Ok) return NULL;
  return g;
}

void gp_gfx_delete(void *g) {
  if (g) GdipDeleteGraphics((GpGraphics *)g);
}

void gp_gfx_set_quality(void *g, int clear_type) {
  GpGraphics *gr = (GpGraphics *)g;
  GdipSetSmoothingMode(gr, SmoothingModeAntiAlias);
  GdipSetPixelOffsetMode(gr, PixelOffsetModeHighQuality);
  GdipSetInterpolationMode(gr, InterpolationModeHighQualityBicubic);
  GdipSetTextRenderingHint(gr, clear_type ? TextRenderingHintClearTypeGridFit : TextRenderingHintAntiAliasGridFit);
}

void gp_gfx_clear(void *g, uint32_t argb) {
  GdipGraphicsClear((GpGraphics *)g, argb);
}

static GpPath *make_round_path(float x, float y, float w, float h, float r) {
  if (r < 0) r = 0;
  if (r > w / 2) r = w / 2;
  if (r > h / 2) r = h / 2;
  GpPath *p = NULL;
  GdipCreatePath(FillModeWinding, &p);
  if (!p) return NULL;
  if (r <= 0.01f) {
    GdipAddPathRectangle(p, x, y, w, h);
    return p;
  }
  float d = r * 2;
  GdipAddPathArc(p, x, y, d, d, 180, 90);
  GdipAddPathArc(p, x + w - d, y, d, d, 270, 90);
  GdipAddPathArc(p, x + w - d, y + h - d, d, d, 0, 90);
  GdipAddPathArc(p, x, y + h - d, d, d, 90, 90);
  GdipClosePathFigure(p);
  return p;
}

void gp_fill_rect(void *g, float x, float y, float w, float h, uint32_t argb) {
  GpSolidFill *b = NULL;
  if (GdipCreateSolidFill(argb, &b) != Ok) return;
  GdipFillRectangle((GpGraphics *)g, b, x, y, w, h);
  GdipDeleteBrush(b);
}

void gp_fill_round_rect(void *g, float x, float y, float w, float h, float r, uint32_t argb) {
  GpPath *p = make_round_path(x, y, w, h, r);
  GpSolidFill *b = NULL;
  if (!p) return;
  if (GdipCreateSolidFill(argb, &b) == Ok) {
    GdipFillPath((GpGraphics *)g, b, p);
    GdipDeleteBrush(b);
  }
  GdipDeletePath(p);
}

void gp_stroke_round_rect(void *g, float x, float y, float w, float h, float r, uint32_t argb, float sw) {
  GpPath *p = make_round_path(x, y, w, h, r);
  GpPen *pen = NULL;
  if (!p) return;
  if (GdipCreatePen1(argb, sw, UnitPixel, &pen) == Ok) {
    GdipSetPenLineJoin(pen, LineJoinRound);
    GdipDrawPath((GpGraphics *)g, pen, p);
    GdipDeletePen(pen);
  }
  GdipDeletePath(p);
}

void gp_stroke_rect(void *g, float x, float y, float w, float h, uint32_t argb, float sw) {
  GpPen *pen = NULL;
  if (GdipCreatePen1(argb, sw, UnitPixel, &pen) != Ok) return;
  GdipDrawRectangle((GpGraphics *)g, pen, x, y, w, h);
  GdipDeletePen(pen);
}

void gp_fill_ellipse(void *g, float x, float y, float w, float h, uint32_t argb) {
  GpSolidFill *b = NULL;
  if (GdipCreateSolidFill(argb, &b) != Ok) return;
  GdipFillEllipse((GpGraphics *)g, b, x, y, w, h);
  GdipDeleteBrush(b);
}

void gp_stroke_ellipse(void *g, float x, float y, float w, float h, uint32_t argb, float sw) {
  GpPen *pen = NULL;
  if (GdipCreatePen1(argb, sw, UnitPixel, &pen) != Ok) return;
  GdipDrawEllipse((GpGraphics *)g, pen, x, y, w, h);
  GdipDeletePen(pen);
}

void gp_stroke_line(void *g, float x1, float y1, float x2, float y2, uint32_t argb, float sw) {
  GpPen *pen = NULL;
  if (GdipCreatePen1(argb, sw, UnitPixel, &pen) != Ok) return;
  GdipSetPenStartCap(pen, LineCapRound);
  GdipSetPenEndCap(pen, LineCapRound);
  GdipDrawLine((GpGraphics *)g, pen, x1, y1, x2, y2);
  GdipDeletePen(pen);
}

void gp_stroke_arc(void *g, float cx, float cy, float r, float start, float sweep, uint32_t argb, float sw) {
  GpPen *pen = NULL;
  if (GdipCreatePen1(argb, sw, UnitPixel, &pen) != Ok) return;
  GdipSetPenStartCap(pen, LineCapRound);
  GdipSetPenEndCap(pen, LineCapRound);
  GdipDrawArc((GpGraphics *)g, pen, cx - r, cy - r, r * 2, r * 2, start, sweep);
  GdipDeletePen(pen);
}

void gp_stroke_round_arc(void *g, float x, float y, float w, float h, float start, float sweep, uint32_t argb, float sw) {
  GpPen *pen = NULL;
  if (GdipCreatePen1(argb, sw, UnitPixel, &pen) != Ok) return;
  GdipSetPenStartCap(pen, LineCapRound);
  GdipSetPenEndCap(pen, LineCapRound);
  GdipDrawArc((GpGraphics *)g, pen, x, y, w, h, start, sweep);
  GdipDeletePen(pen);
}

void gp_fill_polygon(void *g, const float *pts, int n, uint32_t argb) {
  if (n < 3) return;
  PointF *p = (PointF *)malloc(sizeof(PointF) * n);
  if (!p) return;
  for (int i = 0; i < n; i++) {
    p[i].X = pts[i * 2];
    p[i].Y = pts[i * 2 + 1];
  }
  GpSolidFill *b = NULL;
  if (GdipCreateSolidFill(argb, &b) == Ok) {
    GdipFillPolygon((GpGraphics *)g, b, p, n, FillModeWinding);
    GdipDeleteBrush(b);
  }
  free(p);
}

void *gp_clip_save(void *g) {
  GraphicsState s = 0;
  if (GdipSaveGraphics((GpGraphics *)g, &s) != Ok) return NULL;
  return (void *)(uintptr_t)s;
}

void gp_clip_restore(void *g, void *state) {
  if (!state) return;
  GdipRestoreGraphics((GpGraphics *)g, (GraphicsState)(uintptr_t)state);
}

void gp_clip_rect(void *g, float x, float y, float w, float h) {
  GdipSetClipRect((GpGraphics *)g, x, y, w, h, CombineModeIntersect);
}

int gp_register_font_file(const wchar_t *path, wchar_t *names, int name_cap) {
  if (name_cap > 0) names[0] = 0;
  if (!g_private_collection) {
    if (GdipNewPrivateFontCollection(&g_private_collection) != Ok || !g_private_collection) {
      g_private_collection = NULL;
      return 0;
    }
  }
  if (GdipPrivateAddFontFile(g_private_collection, path) != Ok) return 0;
  INT count = 0;
  GdipGetFontCollectionFamilyCount(g_private_collection, &count);
  GpFontFamily *fams[32];
  int added = 0;
  if (count > 0) {
    if (count > 32) count = 32;
    INT found = 0;
    if (GdipGetFontCollectionFamilyList(g_private_collection, count, fams, &found) == Ok) {
      for (INT i = 0; i < found && g_reg_count < 16; i++) {
        GpRegFamily *rf = &g_reg_families[g_reg_count];
        GdipGetFamilyName(fams[i], rf->name, 0);
        rf->family = fams[i];
        g_reg_count++;
        added++;
        if (names && name_cap > 0) {
          int cur = (int)wcslen(names);
          int n = (int)wcslen(rf->name);
          if (cur > 0 && cur + 1 < name_cap) { names[cur++] = L','; names[cur] = 0; }
          if (cur + n < name_cap) { memcpy(names + cur, rf->name, (n + 1) * sizeof(WCHAR)); }
        }
      }
    }
  }
  return added;
}

void *gp_font_create(const wchar_t *name, float px, int style) {
  GpFontFamily *fam = NULL;
  GpFont *font = NULL;
  GpStatus st = GenericError;
  for (int i = 0; i < g_reg_count; i++) {
    if (_wcsicmp(g_reg_families[i].name, name) == 0) {
      fam = g_reg_families[i].family;
      st = Ok;
      break;
    }
  }
  if (st == Ok && fam) {
    if (GdipCreateFont(fam, px, style, UnitPixel, &font) != Ok || !font) {
      // Variable/single-weight fonts may not expose a Bold face: fall back to
      // the regular face; Windows will render it upright.
      if (GdipCreateFont(fam, px, FontStyleRegular, UnitPixel, &font) != Ok || !font) {
        fam = NULL;
      }
    }
    if (fam && font) {
      GPFont *f = (GPFont *)calloc(1, sizeof(GPFont));
      if (!f) { GdipDeleteFont(font); return NULL; }
      f->font = font;
      f->family = NULL; // owned by the private collection
      f->px = px;
      f->pad_x = px / 6.0f;
      f->pad_y = px / 6.0f;
      return f;
    }
  }
  fam = NULL;
  st = GdipCreateFontFamilyFromName(name, NULL, &fam);
  if (st != Ok || !fam) {
    st = GdipCreateFontFamilyFromName(L"Segoe UI", NULL, &fam);
    if (st != Ok || !fam) {
      st = GdipCreateFontFamilyFromName(L"Tahoma", NULL, &fam);
      if (st != Ok || !fam) return NULL;
    }
  }
  if (GdipCreateFont(fam, px, style, UnitPixel, &font) != Ok || !font) {
    GdipDeleteFontFamily(fam);
    return NULL;
  }
  GPFont *f = (GPFont *)calloc(1, sizeof(GPFont));
  if (!f) {
    GdipDeleteFont(font);
    GdipDeleteFontFamily(fam);
    return NULL;
  }
  f->font = font;
  f->family = fam;
  f->px = px;
  // GDI+ reserves em/6 around text in its layout rectangle. Compensating for
  // it gives us pixel-accurate top-left placement for every span we draw.
  f->pad_x = px / 6.0f;
  f->pad_y = px / 6.0f;
  return f;
}

void gp_font_free(void *f) {
  GPFont *font = (GPFont *)f;
  if (!font) return;
  if (font->font) GdipDeleteFont(font->font);
  if (font->family) GdipDeleteFontFamily(font->family);
  free(font);
}

float gp_font_px(void *f) {
  GPFont *font = (GPFont *)f;
  return font ? font->px : 0;
}

static GpStringFormat *pick_format(int align, int trim) {
  if (trim) return g_fmt_ellipsis;
  if (align == 1) return g_fmt_center;
  if (align == 2) return g_fmt_far;
  return g_fmt_near;
}

float gp_text_measure(void *g, void *font_handle, const wchar_t *s, int len, float *out_h) {
  GPFont *font = (GPFont *)font_handle;
  if (!font || !g || len <= 0) {
    if (out_h) *out_h = 0;
    return 0;
  }
  RectF layout = {0, 0, 100000.0f, 1000.0f};
  RectF box = {0, 0, 0, 0};
  int fitted = 0, lines = 0;
  if (GdipMeasureString((GpGraphics *)g, s, len, font->font, &layout, g_fmt_near, &box, &fitted, &lines) != Ok) {
    if (out_h) *out_h = 0;
    return 0;
  }
  if (out_h) *out_h = box.Height;
  float w = box.Width - font->pad_x;
  if (w < 0) w = 0;
  return w;
}

// gp_text_advance measures the tight glyph advance of s with the GDI+ generic
// typographic format (no layout padding on either side), used to align
// highlight boxes exactly over proportionally drawn UI text.
float gp_text_advance(void *g, void *font_handle, const wchar_t *s, int len) {
  GPFont *font = (GPFont *)font_handle;
  if (!font || !g || len <= 0) return 0;
  GpStringFormat *fmt = NULL;
  if (GdipStringFormatGetGenericTypographic(&fmt) != Ok || !fmt) return 0;
  RectF layout = {0, 0, 100000.0f, 1000.0f};
  RectF box = {0, 0, 0, 0};
  int fitted = 0, lines = 0;
  float w = 0;
  if (GdipMeasureString((GpGraphics *)g, s, len, font->font, &layout, fmt, &box, &fitted, &lines) == Ok) {
    w = box.Width;
  }
  GdipDeleteStringFormat(fmt);
  return w;
}

void gp_text_draw(void *g, void *font_handle, const wchar_t *s, int len, float x, float y, float w, float h,
                  uint32_t argb, int align, int trim) {
  GPFont *font = (GPFont *)font_handle;
  if (!font || !g || len <= 0) return;
  GpSolidFill *b = NULL;
  if (GdipCreateSolidFill(argb, &b) != Ok) return;
  GpStringFormat *fmt = pick_format(align, trim);
  RectF layout = {x - font->pad_x, y - font->pad_y, w + font->pad_x * 2, h + font->pad_y * 2};
  GdipDrawString((GpGraphics *)g, s, len, font->font, &layout, fmt, b);
  GdipDeleteBrush(b);
}

int gp_image_draw(void *g, const wchar_t *path, float x, float y, float w, float h) {
  if (!g || !path) return 0;
  GpImage *img = NULL;
  if (GdipLoadImageFromFile(path, &img) != Ok || !img) return 0;
  GpGraphics *gr = (GpGraphics *)g;
  GdipSetInterpolationMode(gr, InterpolationModeHighQualityBicubic);
  GdipSetPixelOffsetMode(gr, PixelOffsetModeHighQuality);
  GdipDrawImageRect(gr, img, x, y, w, h);
  GdipDisposeImage(img);
  return 1;
}

void *gp_image_open(const wchar_t *path, int *out_w, int *out_h) {
  if (out_w) *out_w = 0;
  if (out_h) *out_h = 0;
  if (!path) return NULL;
  GpImage *img = NULL;
  if (GdipLoadImageFromFile(path, &img) != Ok || !img) return NULL;
  UINT w = 0, h = 0;
  GdipGetImageWidth(img, &w);
  GdipGetImageHeight(img, &h);
  if (out_w) *out_w = (int)w;
  if (out_h) *out_h = (int)h;
  return (void *)img;
}

void gp_image_close(void *img) {
  if (img) GdipDisposeImage((GpImage *)img);
}

int gp_image_paint(void *g, void *img, float x, float y, float w, float h) {
  if (!g || !img) return 0;
  GpGraphics *gr = (GpGraphics *)g;
  GdipSetInterpolationMode(gr, InterpolationModeHighQualityBicubic);
  GdipSetPixelOffsetMode(gr, PixelOffsetModeHighQuality);
  return GdipDrawImageRect(gr, (GpImage *)img, x, y, w, h) == Ok ? 1 : 0;
}
