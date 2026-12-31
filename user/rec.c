/* rec.c - records from /dev/dsp into a WAV file and says what it heard
 * (W60-S04): rec FILE SECONDS [HZ [CHANNELS]], 48000 Hz and 2 channels
 * unless told otherwise, 16-bit samples. The last line has the length, the
 * loudest sample and the pitch (zero crossings), so that a microphone can
 * be checked without playing anything. Built against Linux's
 * <linux/soundcard.h>. Never plays. make record-smoke uses it.
 * Docs: docs/man/man1/rec.1, ADR-0022. */
#include <errno.h>
#include <fcntl.h>
#include <linux/soundcard.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <unistd.h>

enum { WAV_HEADER = 44, SAMPLE_BYTES = 2 };

static int fail(const char *what) {
    printf("rec: FAIL %s: %s\n", what, strerror(errno));
    return 1;
}

static uint8_t *put(uint8_t *p, uint32_t v, int bytes) {
    for (int i = 0; i < bytes; i++) *p++ = (uint8_t)(v >> (8 * i));
    return p;
}

static void header(uint8_t *h, uint32_t bytes, int hz, int channels) {
    memcpy(h, "RIFF", 4);
    put(h + 4, WAV_HEADER - 8 + bytes, 4);
    memcpy(h + 8, "WAVEfmt ", 8);
    uint8_t *p = put(h + 16, 16, 4);                 /* the fmt chunk's size */
    p = put(put(p, 1, 2), (uint32_t)channels, 2);    /* PCM */
    p = put(put(p, (uint32_t)hz, 4), (uint32_t)(hz * channels * SAMPLE_BYTES), 4);
    p = put(put(p, (uint32_t)(channels * SAMPLE_BYTES), 2), 8 * SAMPLE_BYTES, 2);
    memcpy(p, "data", 4);
    put(p + 4, bytes, 4);
}

static int record(int fd, int out, int hz, int channels, uint32_t total) {
    static int16_t buf[4096];
    uint32_t done = 0;
    int peak = 0, crossings = 0, last = 0;
    while (done < total) {
        size_t want = total - done < sizeof buf ? total - done : sizeof buf;
        ssize_t n = read(fd, buf, want);
        if (n <= 0) return fail("read");
        if (write(out, buf, (size_t)n) != n) return fail("write");
        for (ssize_t i = 0; i < n / SAMPLE_BYTES; i += channels) {
            int v = buf[i];
            peak = v > peak ? v : -v > peak ? -v : peak;
            crossings += (last < 0) != (v < 0);
            last = v;
        }
        done += (uint32_t)n;
    }
    double s = (double)total / (hz * channels * SAMPLE_BYTES);
    printf("rec: %.1f s at %d Hz, %d channel%s, peak %d, about %d Hz\n", s, hz, channels,
           channels == 1 ? "" : "s", peak, (int)(crossings / 2 / s + 0.5));
    return 0;
}

int main(int argc, char **argv) {
    int hz = argc > 3 ? atoi(argv[3]) : 48000, channels = argc > 4 ? atoi(argv[4]) : 2;
    double seconds = argc > 2 ? atof(argv[2]) : 0;
    if (argc < 3 || argc > 5 || seconds <= 0 || seconds > 3600 || channels < 1 || channels > 2) {
        puts("usage: rec FILE SECONDS [HZ [CHANNELS]]");
        return 2;
    }
    int fd = open("/dev/dsp", O_RDONLY), format = AFMT_S16_LE;
    if (fd < 0) return fail("/dev/dsp");
    if (ioctl(fd, SNDCTL_DSP_SETFMT, &format) < 0 || format != AFMT_S16_LE ||
        ioctl(fd, SNDCTL_DSP_CHANNELS, &channels) < 0 || ioctl(fd, SNDCTL_DSP_SPEED, &hz) < 0)
        return fail("set-up");
    int out = open(argv[1], O_WRONLY | O_CREAT | O_TRUNC, 0644);
    if (out < 0) return fail(argv[1]);
    uint32_t total = (uint32_t)(seconds * hz) * (uint32_t)(channels * SAMPLE_BYTES);
    uint8_t h[WAV_HEADER];
    header(h, total, hz, channels);
    if (write(out, h, sizeof h) != sizeof h) return fail(argv[1]);
    return record(fd, out, hz, channels, total) || close(out);
}
