/* slock's config.h for Burrow (W50-S03): config.def.h with the group
 * Burrow's /etc/group has (nobody, 65534; Debian's nogroup is not there).
 * slock is set-user-id root on an ext2 root (/usr/bin/slock, mkroot.py) to
 * read /etc/shadow, then drops to nobody:nobody before it draws. */

/* user and group to drop privileges to */
static const char *user  = "nobody";
static const char *group = "nobody";

static const char *colorname[NUMCOLS] = {
	[INIT] =   "black",     /* after initialization */
	[INPUT] =  "#005577",   /* during input */
	[FAILED] = "#CC3333",   /* wrong password */
};

/* treat a cleared input like a wrong password (color) */
static const int failonclear = 1;
