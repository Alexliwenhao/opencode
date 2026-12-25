#ifndef OPENCODE_GP_H
#define OPENCODE_GP_H

#include <windows.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

int gp_startup(void);
void gp_shutdown(void);

void *gp_gfx_from_hdc(HDC hdc);
void gp_gfx_delete(void *g);
void gp_gfx_set_quality(void *g, int clear_type);
void gp_gfx_clear(void *g, uint32_t argb);

void gp_fill_rect(void *g, float x, float y, float w, float h, uint32_t argb);
void gp_fill_round_rect(void *g, float x, float y, float w, float h, float r, uint32_t argb);
void gp_stroke_round_rect(void *g, float x, float y, float w, float h, float r, uint32_t argb, float sw);
void gp_stroke_rect(void *g, float x, float y, float w, float h, uint32_t argb, float sw);
void gp_fill_ellipse(void *g, float x, float y, float w, float h, uint32_t argb);
void gp_stroke_ellipse(void *g, float x, float y, float w, float h, uint32_t argb, float sw);
void gp_stroke_line(void *g, float x1, float y1, float x2, float y2, uint32_t argb, float sw);
void gp_stroke_arc(void *g, float cx, float cy, float r, float start, float sweep, uint32_t argb, float sw);
void gp_fill_polygon(void *g, const float *pts, int n, uint32_t argb);
void gp_stroke_round_arc(void *g, float x, float y, float w, float h, float start, float sweep, uint32_t argb, float sw);

void *gp_clip_save(void *g);
void gp_clip_restore(void *g, void *state);
void gp_clip_rect(void *g, float x, float y, float w, float h);

// Registers a font file (TTF/OTF) in a process-private GDI+ font collection.
// Returns the number of font families added; their names are copied into
// names (comma separated) when names != NULL.
int gp_register_font_file(const wchar_t *path, wchar_t *names, int name_cap);
void *gp_font_create(const wchar_t *name, float px, int style);
void gp_font_free(void *f);
float gp_font_px(void *f);
float gp_text_measure(void *g, void *font, const wchar_t *s, int len, float *out_h);
float gp_text_advance(void *g, void *font, const wchar_t *s, int len);
void gp_text_draw(void *g, void *font, const wchar_t *s, int len, float x, float y, float w, float h,
                  uint32_t argb, int align, int trim);
int gp_image_draw(void *g, const wchar_t *path, float x, float y, float w, float h);
// Opens an image file through the GDI+ built-in codecs (PNG/JPEG/GIF/BMP/TIFF/ICO)
// and keeps the decoded image open for repeated scaled paints.
void *gp_image_open(const wchar_t *path, int *out_w, int *out_h);
void gp_image_close(void *img);
int gp_image_paint(void *g, void *img, float x, float y, float w, float h);

#ifdef __cplusplus
}
#endif

#endif
