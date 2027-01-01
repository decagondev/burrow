/* tone.c - plays two tones through /dev/dsp (W22-S02): an A (440 Hz) for a
 * second at 48000 Hz, 16-bit stereo, then an A an octave up (880 Hz) for half
 * a second at 22050 Hz, unsigned 8-bit mono, so both of the card's paths
 * (as is, and converted) are heard. Built against Linux's
 * <linux/soundcard.h>: if Burrow's request numbers or audio_buf_info differ,
 * this fails (W52-S05: GETOPTR too). make sound-smoke records the card in a WAV file and
 * tests/smoke/checkwav.py measures both tones. No libm: the sine comes from
 * a rotation. tone two (W60-S02): two processes, each with /dev/dsp open,
 * play 440 Hz at 48000 Hz and 660 Hz at 44100 Hz for 1.5 s at once. tone HZ MS (W60-S03) plays
 * one note, for a smoke that wants another program's sound beside its own.
 * tone rec (W60-S04) runs /bin/rec while it plays 440 Hz; tone rec FILE HZ
 * LEVEL (W61-S02) records two seconds of that note at that volume.
 * Docs: docs/04-plan/waves/WAVE-22-sound-tablet.md, ADR-0022. */
#include <fcntl.h>
#include <linux/soundcard.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/wait.h>
#include <unistd.h>

#define PI 3.14159265358979323846

/* Where to play: OSS_AUDIODEV, as other OSS programs read it (a monitor's
 * /dev/dsp1, W61-S11), or the PC's own card. */
static const char *device(void) {
    const char *named = getenv("OSS_AUDIODEV");
    return named && *named ? named : "/dev/dsp";
}

static int set(int fd, unsigned long req, int want, const char *what) {
    int v = want;
    if (ioctl(fd, req, &v) < 0) { printf("tone: FAIL %s\n", what); return -1; }
    return v;
}

/* sin and cos of a small angle by their series: enough for one step. */
static void step(double w, double *c, double *s) {
    double w2 = w * w;
    *c = 1 - w2 / 2 + w2 * w2 / 24 - w2 * w2 * w2 / 720;
    *s = w - w * w2 / 6 + w * w2 * w2 / 120 - w * w2 * w2 * w2 / 5040;
}

/* Plays hz for ms at rate, 16-bit stereo or 8-bit mono. */
static int play(int fd, int hz, int ms, int rate, int s16) {
    double c, s, x = 1, y = 0;   /* the point (x, y) turns by w each sample */
    step(2 * PI * hz / rate, &c, &s);
    uint8_t buf[4096];
    int n = 0;
    long frames = (long)rate * ms / 1000;   /* ten minutes of it do not fit an int */
    for (long i = 0; i < frames; i++) {
        double nx = x * c - y * s;
        y = x * s + y * c;
        x = nx;
        if (s16) {
            int16_t v = (int16_t)(y * 12000);
            buf[n++] = (uint8_t)v; buf[n++] = (uint8_t)(v >> 8);
            buf[n++] = (uint8_t)v; buf[n++] = (uint8_t)(v >> 8);
        } else {
            buf[n++] = (uint8_t)(128 + (int)(y * 90));
        }
        if (n == sizeof buf || i == frames - 1) {
            if (write(fd, buf, n) != n) { puts("tone: FAIL write"); return -1; }
            n = 0;
        }
    }
    return 0;
}

/* One note in a stream of its own: ms of hz at rate, 16-bit stereo. */
static int voice(int hz, int ms, int rate) {
    int fd = open(device(), O_WRONLY);
    if (fd < 0) { puts("tone: FAIL no /dev/dsp for a voice"); return 1; }
    if (set(fd, SNDCTL_DSP_SETFMT, AFMT_S16_LE, "SETFMT") != AFMT_S16_LE ||
        set(fd, SNDCTL_DSP_CHANNELS, 2, "CHANNELS") != 2 ||
        set(fd, SNDCTL_DSP_SPEED, rate, "SPEED") != rate) {
        puts("tone: FAIL a voice's set-up");
        return 1;
    }
    return play(fd, hz, ms, rate, 1) || close(fd);
}

static int two(void) {
    pid_t p = fork();
    if (p == 0) _exit(voice(660, 1500, 44100));
    int mine = voice(440, 1500, 48000), other = -1;
    if (p < 0 || waitpid(p, &other, 0) != p || mine || other) { puts("tone: FAIL two voices"); return 1; }
    puts("tone: two voices ok");
    return 0;
}

static int while_recording(const char *file, const char *seconds, int hz) {
    pid_t p = fork();
    if (p == 0) _exit(voice(hz, 1000 * (atoi(seconds) + 1), 48000));
    execl("/bin/rec", "rec", file, seconds, (char *)0);
    puts("tone: FAIL no /bin/rec");
    return 1;
}

/* The card's volume, 0 to 100 on both sides. */
static int volume(int level) {
    int fd = open("/dev/mixer", O_RDWR), v = level | level << 8;
    if (fd < 0 || ioctl(fd, SOUND_MIXER_WRITE_VOLUME, &v) < 0) { puts("tone: FAIL volume"); return 1; }
    return close(fd);
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "two") == 0) return two();
    if (argc == 5 && strcmp(argv[1], "rec") == 0)
        return volume(atoi(argv[4])) || while_recording(argv[2], "2", atoi(argv[3]));
    if (argc > 1 && strcmp(argv[1], "rec") == 0) return while_recording("/tmp/while.wav", "1", 440);
    if (argc == 3) {
        int bad = voice(atoi(argv[1]), atoi(argv[2]), 48000);
        if (!bad) printf("tone: %s Hz ok\n", argv[1]);
        return bad;
    }
    int fd = open(device(), O_WRONLY);
    if (fd < 0) { puts("tone: FAIL no /dev/dsp"); return 1; }
    if (set(fd, SNDCTL_DSP_SETFMT, AFMT_S16_LE, "SETFMT") != AFMT_S16_LE ||
        set(fd, SNDCTL_DSP_CHANNELS, 2, "CHANNELS") != 2 ||
        set(fd, SNDCTL_DSP_SPEED, 48000, "SPEED") != 48000) {
        puts("tone: FAIL set-up");
        return 1;
    }
    audio_buf_info info;
    if (ioctl(fd, SNDCTL_DSP_GETOSPACE, &info) < 0) { puts("tone: FAIL GETOSPACE"); return 1; }
    printf("tone: 48000 Hz s16 stereo, %d of %d fragments of %d bytes free\n",
           info.fragments, info.fragstotal, info.fragsize);
    if (play(fd, 440, 1000, 48000, 1)) return 1;
    if (ioctl(fd, SNDCTL_DSP_SYNC, 0) < 0) { puts("tone: FAIL SYNC"); return 1; }
    count_info ci;   /* ALSA's pcm_oss asks for its pointer so (BUG-0244) */
    if (ioctl(fd, SNDCTL_DSP_GETOPTR, &ci) < 0 || ci.bytes != 48000 * 4) {
        puts("tone: FAIL GETOPTR: the second's 192000 bytes played");
        return 1;
    }
    if (set(fd, SNDCTL_DSP_SPEED, 22050, "SPEED") != 22050 ||
        set(fd, SNDCTL_DSP_SETFMT, AFMT_U8, "SETFMT") != AFMT_U8 ||
        set(fd, SNDCTL_DSP_CHANNELS, 1, "CHANNELS") != 1) {
        puts("tone: FAIL second set-up");
        return 1;
    }
    puts("tone: 22050 Hz u8 mono");
    if (play(fd, 880, 500, 22050, 0)) return 1;
    int delay = -1;
    ioctl(fd, SNDCTL_DSP_GETODELAY, &delay);
    printf("tone: %d bytes still to play\n", delay);
    close(fd);   /* drains */
    puts("tone: ok");
    return 0;
}
