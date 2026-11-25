/* gtkbench.c - GTK 3's numbers for make gtk-bench (W32-S06): a window of
 * the widgets programs use (buttons, entries, a switch, a scale, a text
 * view with a page of text, a list), started through stopwatch, which puts
 * the exec's time in QTBENCH_T0 (CLOCK_MONOTONIC, ns; GLib's monotonic time
 * is the same clock). Prints "gtkbench: first-frame-ms N" (the exec to the
 * end of the first paint: loading the libraries, fonts, the theme and the
 * first draw), "gtkbench: redraw-ms N" (the window's whole draw, averaged
 * over REDRAWS redraws; the frame clock's pacing is left out) and
 * "gtkbench: done", then quits. Runs the same on the host's Xvfb (make
 * gtk-bench compares them). Never writes a file.
 * Docs: docs/04-plan/waves/WAVE-32-gtk.md (S06). */
#include <gtk/gtk.h>
#include <stdio.h>
#include <stdlib.h>

enum { REDRAWS = 30, BUTTONS = 24, LINES = 60, ROWS = 40 };

static gint64 t0_us;           /* the exec, from stopwatch */
static gint64 draw_start_us;   /* the current draw's start */
static gint64 drawn_us;        /* the sum of the timed draws */
static int draws;              /* draws seen, the first one included */

static gboolean draw_begins(GtkWidget *w, cairo_t *cr, gpointer data) {
    (void)w, (void)cr, (void)data;
    draw_start_us = g_get_monotonic_time();
    return FALSE;
}

/* draw_ends: after the window and its children drew. The first draw ends the
 * start-up; the next REDRAWS are timed, each asking for the next. */
static gboolean draw_ends(GtkWidget *w, cairo_t *cr, gpointer data) {
    (void)cr, (void)data;
    gint64 now = g_get_monotonic_time();
    if (draws == 0)
        printf("gtkbench: first-frame-ms %.1f\n", (now - t0_us) / 1000.0);
    else
        drawn_us += now - draw_start_us;
    if (draws++ < REDRAWS) {
        gtk_widget_queue_draw(w);
    } else {
        printf("gtkbench: redraw-ms %.2f\ngtkbench: done\n", drawn_us / 1000.0 / REDRAWS);
        fflush(stdout);
        gtk_main_quit();
    }
    fflush(stdout);
    return FALSE;
}

static GtkWidget *text_view(void) {
    GtkWidget *view = gtk_text_view_new();
    GtkTextBuffer *buf = gtk_text_view_get_buffer(GTK_TEXT_VIEW(view));
    for (int i = 0; i < LINES; i++) {
        char line[96];
        snprintf(line, sizeof line, "line %d: the quick brown fox jumps over the lazy dog\n", i);
        gtk_text_buffer_insert_at_cursor(buf, line, -1);
    }
    GtkWidget *scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_container_add(GTK_CONTAINER(scroll), view);
    gtk_widget_set_hexpand(scroll, TRUE);
    gtk_widget_set_vexpand(scroll, TRUE);
    return scroll;
}

static GtkWidget *list(void) {
    GtkWidget *box = gtk_list_box_new();
    for (int i = 0; i < ROWS; i++) {
        char row[32];
        snprintf(row, sizeof row, "row %d", i);
        gtk_container_add(GTK_CONTAINER(box), gtk_label_new(row));
    }
    GtkWidget *scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_container_add(GTK_CONTAINER(scroll), box);
    gtk_widget_set_vexpand(scroll, TRUE);
    return scroll;
}

static GtkWidget *controls(void) {
    GtkWidget *grid = gtk_grid_new();
    gtk_grid_set_row_spacing(GTK_GRID(grid), 4);
    gtk_grid_set_column_spacing(GTK_GRID(grid), 4);
    for (int i = 0; i < BUTTONS; i++) {
        char name[32];
        snprintf(name, sizeof name, "button %d", i);
        gtk_grid_attach(GTK_GRID(grid), gtk_button_new_with_label(name), i % 6, i / 6, 1, 1);
    }
    GtkWidget *entry = gtk_entry_new();
    gtk_entry_set_text(GTK_ENTRY(entry), "an entry");
    gtk_grid_attach(GTK_GRID(grid), entry, 0, 4, 3, 1);
    gtk_grid_attach(GTK_GRID(grid), gtk_switch_new(), 3, 4, 1, 1);
    gtk_grid_attach(GTK_GRID(grid), gtk_check_button_new_with_label("a check"), 4, 4, 2, 1);
    GtkWidget *scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, 100, 1);
    gtk_range_set_value(GTK_RANGE(scale), 40);
    gtk_grid_attach(GTK_GRID(grid), scale, 0, 5, 6, 1);
    return grid;
}

int main(int argc, char **argv) {
    const char *t0 = getenv("QTBENCH_T0");
    if (!t0) {
        fprintf(stderr, "gtkbench: start me through stopwatch (QTBENCH_T0)\n");
        return 2;
    }
    t0_us = strtoll(t0, NULL, 10) / 1000;
    gtk_init(&argc, &argv);
    GtkWidget *win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(win), "gtkbench");
    gtk_window_set_default_size(GTK_WINDOW(win), 800, 600);
    GtkWidget *panes = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
    GtkWidget *left = gtk_box_new(GTK_ORIENTATION_VERTICAL, 6);
    gtk_box_pack_start(GTK_BOX(left), controls(), FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(left), text_view(), TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(panes), left, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(panes), list(), FALSE, FALSE, 0);
    gtk_container_add(GTK_CONTAINER(win), panes);
    g_signal_connect(win, "draw", G_CALLBACK(draw_begins), NULL);
    g_signal_connect_after(win, "draw", G_CALLBACK(draw_ends), NULL);
    g_signal_connect(win, "destroy", G_CALLBACK(gtk_main_quit), NULL);
    gtk_widget_show_all(win);
    gtk_main();
    return 0;
}
