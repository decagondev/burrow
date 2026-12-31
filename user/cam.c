/* cam.c - what a webcam can do, and pictures from it (W60-S07):
 *   cam [-d DEVICE]                       its name, formats, sizes and rates
 *   cam [-d DEVICE] [-f FORMAT] [-s WxH] [-n COUNT] FILE
 * takes COUNT pictures (1) and writes the last into FILE as the camera made
 * it: a JPEG for MJPG, bare pixels for YUYV. It ends with how many came a
 * second, how many were missed, and a checksum of each different one (CRC-32,
 * the first few), so that a camera whose picture is known can be checked.
 * Plain V4L2 against Linux's <linux/videodev2.h>: mmap'ed buffers and a
 * VIDIOC_DQBUF that waits. make webcam-smoke uses it. Docs: docs/man/man1/cam.1,
 * docs/man/man4/video.4. */
#include <errno.h>
#include <fcntl.h>
#include <linux/videodev2.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <unistd.h>

enum { BUFFERS = 4, SUMS = 8 };

static int fail(const char *what) {
    if (errno == ENODEV) printf("cam: the camera is gone\n");
    else printf("cam: %s: %s\n", what, strerror(errno));
    return 1;
}

static uint32_t crc32(const uint8_t *p, size_t n) {
    uint32_t c = ~0u;
    while (n--) {
        c ^= *p++;
        for (int i = 0; i < 8; i++) c = c >> 1 ^ (c & 1 ? 0xEDB88320u : 0);
    }
    return ~c;
}

static int list(int fd) {
    struct v4l2_capability c;
    if (ioctl(fd, VIDIOC_QUERYCAP, &c) < 0) return fail("VIDIOC_QUERYCAP");
    printf("%s (%s)\n", c.card, c.bus_info);
    for (struct v4l2_fmtdesc f = {.type = V4L2_BUF_TYPE_VIDEO_CAPTURE}; ioctl(fd, VIDIOC_ENUM_FMT, &f) == 0; f.index++) {
        printf("%.4s  %s\n", (char *)&f.pixelformat, f.description);
        for (struct v4l2_frmsizeenum s = {.pixel_format = f.pixelformat}; ioctl(fd, VIDIOC_ENUM_FRAMESIZES, &s) == 0; s.index++) {
            printf("      %4ux%-4u ", s.discrete.width, s.discrete.height);
            struct v4l2_frmivalenum r = {.pixel_format = f.pixelformat, .width = s.discrete.width, .height = s.discrete.height};
            for (; ioctl(fd, VIDIOC_ENUM_FRAMEINTERVALS, &r) == 0; r.index++)
                printf(" %.4g", (double)r.discrete.denominator / r.discrete.numerator);
            printf(" a second\n");
        }
    }
    return 0;
}

static int save(const char *file, const void *p, size_t n) {
    int fd = open(file, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    if (fd < 0 || write(fd, p, n) != (ssize_t)n || close(fd) < 0) return fail(file);
    return 0;
}

static double seconds(struct timeval t) { return (double)t.tv_sec + (double)t.tv_usec / 1e6; }

/* take counts pictures as they come; the last is written to file. */
static int take(int fd, uint8_t *map[], const struct v4l2_pix_format *f, int count, const char *file) {
    uint32_t sums[SUMS] = {0};
    int different = 0;
    double first = 0, last = 0;
    unsigned number = 0;
    for (int i = 0; i < count; i++) {
        struct v4l2_buffer b = {.type = V4L2_BUF_TYPE_VIDEO_CAPTURE, .memory = V4L2_MEMORY_MMAP};
        if (ioctl(fd, VIDIOC_DQBUF, &b) < 0) return fail("VIDIOC_DQBUF");
        last = seconds(b.timestamp);
        if (i == 0) first = last;
        number = b.sequence;
        uint32_t sum = crc32(map[b.index], b.bytesused);
        int j = 0;
        while (j < different && sums[j] != sum) j++;
        if (j == different && different < SUMS) sums[different++] = sum;
        if (i == count - 1 && save(file, map[b.index], b.bytesused)) return 1;
        if (ioctl(fd, VIDIOC_QBUF, &b) < 0) return fail("VIDIOC_QBUF");
    }
    printf("cam: %d of %ux%u %.4s", count, f->width, f->height, (const char *)&f->pixelformat);
    if (count > 1 && last > first) printf(", %.1f a second", (count - 1) / (last - first));
    printf(", %u missed, sums", number + 1 - (unsigned)count);
    for (int j = 0; j < different; j++) printf(" %08x", sums[j]);
    printf("\n");
    return 0;
}

static int stream(int fd, const char *format, int w, int h, int count, const char *file) {
    struct v4l2_format f = {.type = V4L2_BUF_TYPE_VIDEO_CAPTURE};
    if (ioctl(fd, VIDIOC_G_FMT, &f) < 0) return fail("VIDIOC_G_FMT");
    if (format) memcpy(&f.fmt.pix.pixelformat, format, 4);
    if (w) f.fmt.pix.width = (unsigned)w, f.fmt.pix.height = (unsigned)h;
    if (ioctl(fd, VIDIOC_S_FMT, &f) < 0) return fail("VIDIOC_S_FMT");
    struct v4l2_requestbuffers r = {.count = BUFFERS, .type = f.type, .memory = V4L2_MEMORY_MMAP};
    if (ioctl(fd, VIDIOC_REQBUFS, &r) < 0) return fail("VIDIOC_REQBUFS");
    uint8_t *map[BUFFERS];
    for (unsigned i = 0; i < r.count && i < BUFFERS; i++) {
        struct v4l2_buffer b = {.index = i, .type = f.type, .memory = V4L2_MEMORY_MMAP};
        if (ioctl(fd, VIDIOC_QUERYBUF, &b) < 0) return fail("VIDIOC_QUERYBUF");
        map[i] = mmap(0, b.length, PROT_READ | PROT_WRITE, MAP_SHARED, fd, b.m.offset);
        if (map[i] == MAP_FAILED) return fail("mmap");
        if (ioctl(fd, VIDIOC_QBUF, &b) < 0) return fail("VIDIOC_QBUF");
    }
    if (ioctl(fd, VIDIOC_STREAMON, &f.type) < 0) return fail("VIDIOC_STREAMON");
    int bad = take(fd, map, &f.fmt.pix, count, file);
    ioctl(fd, VIDIOC_STREAMOFF, &f.type);
    return bad;
}

int main(int argc, char **argv) {
    const char *device = "/dev/video0", *format = 0;
    int w = 0, h = 0, count = 1;
    for (int o; (o = getopt(argc, argv, "d:f:s:n:")) != -1;) {
        if (o == 'd') device = optarg;
        else if (o == 'f' && strlen(optarg) == 4) format = optarg;
        else if (o == 's' && sscanf(optarg, "%dx%d", &w, &h) == 2) continue;
        else if (o == 'n' && (count = atoi(optarg)) > 0) continue;
        else {
            fprintf(stderr, "usage: cam [-d device] [-f format] [-s WxH] [-n count] [file]\n");
            return 2;
        }
    }
    int fd = open(device, O_RDWR);
    if (fd < 0) return fail(device);
    return optind < argc ? stream(fd, format, w, h, count, argv[optind]) : list(fd);
}
