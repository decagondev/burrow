/*
 * burrowtoraster.c - Burrow's print filter (W56-S07): a PDF, text or image
 * file as CUPS raster, drawn by MuPDF, for printers that take only raster
 * (all that IPP Everywhere promises). CUPS's rastertopwg makes the
 * printer's own format of it. Run by cupsd as user lp:
 *   burrowtoraster job user title copies options [file]
 * with PPD naming the queue's file and CONTENT_TYPE the document's type.
 *
 * A page keeps its size where it fits the paper, is shrunk where it does
 * not (or fitted with -o fit-to-page), and turned when only its orientation
 * differs. Pages come from page-ranges; copies are made here only when the
 * printer cannot (cupsManualCopies). Back sides are mirrored or turned as
 * the PPD's cupsBackSide says. Pages are drawn in bands, so that memory
 * does not grow with the resolution.
 *
 * Never writes files, runs PostScript or reaches the network. Not done:
 * number-up, 16-bit, AdobeRGB and CMYK raster (refused with a message).
 * Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S07), PRINTING.md.
 */
#include <cups/cups.h>
#include <cups/ppd.h>
#include <cups/raster.h>
#include <mupdf/fitz.h>
#include <mupdf/pdf.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <unistd.h>

#define BAND_ROWS 256
#define SAME_SIZE_PT 9.0f /* a page this near the paper's size is that size */
#define TEXT_SIZE_PT 10.0f

struct job {
	fz_context *ctx;
	fz_document *doc;
	cups_raster_t *out;
	cups_page_header2_t head;
	const char *back;   /* cupsBackSide */
	const char *ranges; /* page-ranges, or NULL */
	int fit;            /* -o fit-to-page */
	unsigned sheets;    /* sides written, for the back sides */
};

static int option_true(const char *v)
{
	return v && (!*v || !strcasecmp(v, "true") || !strcasecmp(v, "yes") || !strcasecmp(v, "on"));
}

/* wanted says whether page n (from 1) is in "1-3,5,8-". */
static int wanted(const char *ranges, long n)
{
	const char *p = ranges;

	if (!p || !*p)
		return 1;
	while (*p) {
		char *end;
		long from = strtol(p, &end, 10), to = from;

		if (*end == '-') {
			p = end + 1;
			to = strtol(p, &end, 10);
			if (end == p)
				to = LONG_MAX;
		}
		if (n >= from && n <= to)
			return 1;
		if (*end != ',')
			return 0;
		p = end + 1;
	}
	return 0;
}

/* raster_format fills the header from the PPD and the options. */
static int raster_format(struct job *j, ppd_file_t *ppd, int n, cups_option_t *opts)
{
	cups_page_header2_t *h = &j->head;
	int gray, bits;

	if (cupsRasterInterpretPPD(h, ppd, n, opts, NULL)) {
		fprintf(stderr, "ERROR: the queue's PPD cannot be read: %s\n", cupsRasterErrorString());
		return -1;
	}
	gray = h->cupsColorSpace == CUPS_CSPACE_W || h->cupsColorSpace == CUPS_CSPACE_SW || h->cupsColorSpace == CUPS_CSPACE_K;
	bits = (int)h->cupsBitsPerColor;
	if (h->cupsColorOrder != CUPS_ORDER_CHUNKED ||
	    !((h->cupsColorSpace == CUPS_CSPACE_K && bits == 1) ||
	      (bits == 8 && (gray || h->cupsColorSpace == CUPS_CSPACE_RGB || h->cupsColorSpace == CUPS_CSPACE_SRGB)))) {
		fprintf(stderr, "ERROR: ColorModel wants colour space %u with %d bits, which is not drawn here; choose Gray or RGB\n",
			h->cupsColorSpace, bits);
		return -1;
	}
	h->cupsNumColors = gray ? 1 : 3;
	h->cupsBitsPerPixel = h->cupsNumColors * (unsigned)bits;
	h->cupsBytesPerLine = (h->cupsWidth * h->cupsBitsPerPixel + 7) / 8;
	h->NumCopies = 1;
	if (!h->cupsWidth || !h->cupsHeight || !h->HWResolution[0] || !h->HWResolution[1]) {
		fprintf(stderr, "ERROR: the paper has no size\n");
		return -1;
	}
	return 0;
}

/* placed is the matrix from a page's points to the raster's pixels. */
static fz_matrix placed(struct job *j, fz_rect page)
{
	const cups_page_header2_t *h = &j->head;
	float pw = h->cupsPageSize[0], ph = h->cupsPageSize[1];
	float sx = h->HWResolution[0] / 72.0f, sy = h->HWResolution[1] / 72.0f;
	float left = h->cupsImagingBBox[0], top = ph - h->cupsImagingBBox[3];
	float bw = h->cupsWidth / sx, bh = h->cupsHeight / sy; /* what the printer can reach */
	float w = page.x1 - page.x0, hh = page.y1 - page.y0, scale = 1, t;
	fz_matrix m = fz_translate(-page.x0, -page.y0);

	if ((w > hh) != (pw > ph) && w != hh) { /* landscape on portrait paper */
		m = fz_concat(m, fz_concat(fz_rotate(90), fz_translate(hh, 0)));
		t = w, w = hh, hh = t;
	}
	if (j->fit) {
		scale = fz_min(bw / w, bh / hh);
		m = fz_concat(m, fz_scale(scale, scale));
		m = fz_concat(m, fz_translate((bw - w * scale) / 2, (bh - hh * scale) / 2));
	} else {
		if (w > pw + SAME_SIZE_PT || hh > ph + SAME_SIZE_PT) {
			scale = fz_min(bw / w, bh / hh);
			m = fz_concat(m, fz_scale(scale, scale));
		}
		m = fz_concat(m, fz_translate((pw - w * scale) / 2 - left, (ph - hh * scale) / 2 - top));
	}
	m = fz_concat(m, fz_scale(sx, sy));

	if (h->Duplex && !(j->sheets & 1) && j->back) { /* j->sheets counts from 1: this is a back */
		int turn = (!strcasecmp(j->back, "ManualTumble") && h->Tumble) || (!strcasecmp(j->back, "Rotated") && !h->Tumble);
		int flip = !strcasecmp(j->back, "Flipped");

		if (turn || (flip && h->Tumble))
			m = fz_concat(m, fz_concat(fz_scale(-1, 1), fz_translate(h->cupsWidth, 0)));
		if (turn || (flip && !h->Tumble))
			m = fz_concat(m, fz_concat(fz_scale(1, -1), fz_translate(0, h->cupsHeight)));
	}
	return m;
}

/* write_band sends a pixmap's rows; one bit a pixel is MuPDF's halftone. */
static void write_band(struct job *j, fz_pixmap *pix, int y)
{
	fz_context *ctx = j->ctx;
	unsigned line = j->head.cupsBytesPerLine;
	int rows = fz_pixmap_height(ctx, pix), stride, r;
	unsigned char *data;
	fz_bitmap *bit = NULL;

	if (j->head.cupsBitsPerColor == 1) {
		bit = fz_new_bitmap_from_pixmap_band(ctx, pix, NULL, y);
		fz_bitmap_details(bit, NULL, NULL, NULL, &stride);
		data = bit->samples;
	} else {
		data = fz_pixmap_samples(ctx, pix);
		stride = fz_pixmap_stride(ctx, pix);
		if (j->head.cupsColorSpace == CUPS_CSPACE_K)
			for (r = 0; r < rows * stride; r++)
				data[r] = (unsigned char)~data[r];
	}
	for (r = 0; r < rows; r++)
		if (cupsRasterWritePixels(j->out, data + (size_t)r * stride, line) != line)
			fz_throw(ctx, FZ_ERROR_SYSTEM, "the next filter ended");
	fz_drop_bitmap(ctx, bit);
}

/* print_page draws page n (from 0); n < 0 is an empty side. */
static void print_page(struct job *j, int n)
{
	fz_context *ctx = j->ctx;
	fz_display_list *list = NULL;
	fz_page *page = NULL;
	fz_device *dev = NULL;
	fz_pixmap *pix = NULL;
	fz_colorspace *cs = j->head.cupsNumColors == 1 ? fz_device_gray(ctx) : fz_device_rgb(ctx);
	fz_matrix m = fz_identity;
	int y, w = (int)j->head.cupsWidth, h = (int)j->head.cupsHeight;

	fz_var(list);
	fz_var(page);
	fz_var(dev);
	fz_var(pix);
	j->sheets++;
	fz_try(ctx) {
		if (n >= 0) {
			pdf_page *pdf;
			fz_rect box;

			page = fz_load_page(ctx, j->doc, n);
			pdf = pdf_page_from_fz_page(ctx, page); /* NULL: not a PDF */
			box = fz_bound_page(ctx, page);
			if (fz_is_empty_rect(box))
				fz_throw(ctx, FZ_ERROR_FORMAT, "page %d has no size", n + 1);
			m = placed(j, box);
			list = fz_new_display_list(ctx, box);
			dev = fz_new_list_device(ctx, list);
			if (pdf) /* what is marked for the screen only stays off the paper */
				pdf_run_page_with_usage(ctx, pdf, dev, fz_identity, "Print", NULL);
			else
				fz_run_page(ctx, page, dev, fz_identity, NULL);
			fz_close_device(ctx, dev);
			fz_drop_device(ctx, dev);
			dev = NULL;
		}
		if (!cupsRasterWriteHeader2(j->out, &j->head))
			fz_throw(ctx, FZ_ERROR_SYSTEM, "the next filter ended");
		for (y = 0; y < h; y += BAND_ROWS) {
			pix = fz_new_pixmap_with_bbox(ctx, cs, fz_make_irect(0, y, w, fz_mini(y + BAND_ROWS, h)), NULL, 0);
			fz_clear_pixmap_with_value(ctx, pix, 255);
			if (list) {
				dev = fz_new_draw_device(ctx, fz_identity, pix);
				fz_run_display_list(ctx, list, dev, m, fz_infinite_rect, NULL);
				fz_close_device(ctx, dev);
				fz_drop_device(ctx, dev);
				dev = NULL;
			}
			write_band(j, pix, y);
			fz_drop_pixmap(ctx, pix);
			pix = NULL;
		}
	}
	fz_always(ctx) {
		fz_drop_pixmap(ctx, pix);
		fz_drop_device(ctx, dev);
		fz_drop_display_list(ctx, list);
		fz_drop_page(ctx, page);
	}
	fz_catch(ctx)
		fz_rethrow(ctx);
}

static void open_document(struct job *j, const char *file)
{
	fz_context *ctx = j->ctx;
	const char *type = getenv("CONTENT_TYPE");
	fz_stream *in = file ? fz_open_file(ctx, file) : fz_open_file_ptr_no_close(ctx, stdin);
	fz_buffer *all = NULL;

	fz_var(all);
	fz_try(ctx) {
		all = fz_read_all(ctx, in, 0);
		j->doc = fz_open_document_with_buffer(ctx, type ? type : "application/pdf", all);
	}
	fz_always(ctx) {
		fz_drop_buffer(ctx, all);
		fz_drop_stream(ctx, in);
	}
	fz_catch(ctx)
		fz_rethrow(ctx);
	if (fz_needs_password(ctx, j->doc))
		fz_throw(ctx, FZ_ERROR_ARGUMENT, "the document wants a password");
	if (fz_is_document_reflowable(ctx, j->doc))
		fz_layout_document(ctx, j->doc, j->head.cupsPageSize[0], j->head.cupsPageSize[1], TEXT_SIZE_PT);
}

static void print_document(struct job *j, int copies)
{
	int pages = fz_count_pages(j->ctx, j->doc), c, n, sides;

	for (c = 0; c < copies; c++) {
		for (n = sides = 0; n < pages; n++)
			if (wanted(j->ranges, n + 1)) {
				print_page(j, n);
				sides++;
			}
		if (!sides)
			fz_throw(j->ctx, FZ_ERROR_ARGUMENT, "none of its %d pages is in page-ranges=%s", pages, j->ranges ? j->ranges : "");
		if (j->head.Duplex && (sides & 1) && c + 1 < copies)
			print_page(j, -1); /* the next copy starts on a sheet of its own */
	}
}

int main(int argc, char **argv)
{
	struct job j = {0};
	cups_option_t *opts = NULL;
	ppd_file_t *ppd;
	ppd_attr_t *back;
	int n, status = 1, copies;

	if (argc < 6 || argc > 7) {
		fprintf(stderr, "Usage: burrowtoraster job user title copies options [file]\n");
		return 1;
	}
	n = cupsParseOptions(argv[5], 0, &opts);
	ppd = ppdOpenFile(getenv("PPD") ? getenv("PPD") : "");
	if (!ppd) {
		fprintf(stderr, "ERROR: no PPD\n");
		return 1;
	}
	ppdMarkDefaults(ppd);
	cupsMarkOptions(ppd, n, opts);
	if (raster_format(&j, ppd, n, opts))
		return 1;
	back = ppdFindAttr(ppd, "cupsBackSide", NULL);
	j.back = back ? back->value : NULL;
	j.ranges = cupsGetOption("page-ranges", n, opts);
	j.fit = option_true(cupsGetOption("fit-to-page", n, opts));
	copies = ppd->manual_copies && atoi(argv[4]) > 1 ? atoi(argv[4]) : 1;

	fz_var(status);
	fz_var(copies);
	j.ctx = fz_new_context(NULL, NULL, FZ_STORE_DEFAULT);
	j.out = cupsRasterOpen(STDOUT_FILENO, CUPS_RASTER_WRITE);
	if (!j.ctx || !j.out) {
		fprintf(stderr, "ERROR: out of memory\n");
		return 1;
	}
	fz_try(j.ctx) {
		fz_register_document_handlers(j.ctx);
		open_document(&j, argc == 7 ? argv[6] : NULL);
		print_document(&j, copies);
		status = 0;
	}
	fz_catch(j.ctx)
		fprintf(stderr, "ERROR: %s\n", fz_caught_message(j.ctx));
	cupsRasterClose(j.out);
	fz_drop_document(j.ctx, j.doc);
	fz_drop_context(j.ctx);
	ppdClose(ppd);
	return status;
}
