/*
 * xawt-region.c - clip rectangles for AWT's X11 library on a headless-only
 * JDK (W45-S07, scripts/java-xawt.sh). Temurin's Alpine JDK is built with
 * --enable-headless-only, so its libawt.so is compiled with -DHEADLESS, and
 * there RECT_T (java.desktop's unix/native/common/awt/utility/rect.h) is
 * four ints; libawt_xawt.so is compiled without it, where RECT_T is X's
 * XRectangle (four shorts). libawt's RegionToYXBandedRectangles fills the
 * caller's buffer, so every clip libawt_xawt.so took from it was garbage
 * and nothing was drawn. java-xawt.sh compiles libawt_xawt's sources with
 * -DRegionToYXBandedRectangles=xawt_RegionToYXBandedRectangles; this calls
 * libawt's function with records of its own layout and converts them.
 * Same contract as libawt's: a result larger than the caller's initial
 * buffer is malloc'ed and stored at *pRect, which the caller frees.
 * Never changes libawt.so (jlink checks the JDK's files against their sums).
 * Docs: docs/04-plan/waves/WAVE-45-java.md (S07).
 */
#include <stdlib.h>
#include <jni.h>
#include <X11/Xlib.h>

#define XAWT_STACK_RECTS 32

typedef struct { /* RECT_T as libawt.so was compiled: -DHEADLESS */
    int x, y, width, height;
} headless_rect_t;

JNIEXPORT int JNICALL RegionToYXBandedRectangles(JNIEnv *env, jint x1, jint y1, jint x2, jint y2,
                                                 jobject region, headless_rect_t **pRect,
                                                 unsigned int initialBufferSize);

JNIEXPORT int JNICALL xawt_RegionToYXBandedRectangles(JNIEnv *env, jint x1, jint y1, jint x2,
                                                      jint y2, jobject region, XRectangle **pRect,
                                                      unsigned int initialBufferSize)
{
    headless_rect_t stack_rects[XAWT_STACK_RECTS];
    headless_rect_t *own = stack_rects;
    unsigned int count_own = XAWT_STACK_RECTS;
    if (initialBufferSize > count_own) {
        own = malloc(initialBufferSize * sizeof *own);
        if (own == NULL) {
            return 0;
        }
        count_own = initialBufferSize;
    }
    headless_rect_t *got = own;
    int count = RegionToYXBandedRectangles(env, x1, y1, x2, y2, region, &got, count_own);
    XRectangle *out = *pRect;
    if (count > 0 && (unsigned int)count > initialBufferSize) {
        out = malloc((size_t)count * sizeof *out);
        if (out == NULL) {
            count = 0;
        } else {
            *pRect = out;
        }
    }
    for (int i = 0; i < count; i++) {
        out[i].x = (short)got[i].x;
        out[i].y = (short)got[i].y;
        out[i].width = (unsigned short)got[i].width;
        out[i].height = (unsigned short)got[i].height;
    }
    if (got != own) {
        free(got);
    }
    if (own != stack_rects) {
        free(own);
    }
    return count;
}
