/* slstatus's config.h for Burrow (W50-S04): what dwm's bar shows, read
 * once a second: the CPU and memory in use (/proc/stat, /proc/meminfo),
 * the root's disk use (statfs),
 * eth0's receive rate (/sys/class/net), the OSS volume (/dev/mixer, BUG-0215;
 * "n/a" with no sound card) and the local time (S01's zones). Copied over
 * config.h by scripts/x11-basics.sh. Kept short: under 60 characters, so
 * dwm's window title keeps the bar's middle (other smokes' pixels at 400,10).
 * Docs: WAVE-50-everyday-basics.md. */

/* interval between updates (in ms) */
const unsigned int interval = 1000;

/* text to show if no value can be retrieved */
static const char unknown_str[] = "n/a";

/* maximum output string length */
#define MAXLEN 2048

static const struct arg args[] = {
	/* function format          argument */
	{ cpu_perc,    "cpu %s%% ",    NULL },
	{ ram_perc,    "mem %s%% ",    NULL },
	{ disk_perc,   "disk %s%% ",   "/" },
	{ netspeed_rx, "net %s ",      "eth0" },
	{ vol_perc,    "vol %s%% | ",  "/dev/mixer" },
	{ datetime,    "%s ",          "%d %b %H:%M" },
};
