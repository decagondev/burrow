/* libudev.h - the five libudev calls xf86-input-evdev makes, for Burrow's
 * Xorg (W32-S01). Burrow has no udev: evdev only asks udev whether a
 * device is virtual, and handles udev_new() returning NULL. This header and
 * udevstub.c must never grow into a udev: devices are named in xorg.conf.
 * Docs: docs/04-plan/waves/WAVE-32-gtk.md. */
#ifndef BURROW_LIBUDEV_H
#define BURROW_LIBUDEV_H
#include <sys/types.h>

struct udev;
struct udev_device;

struct udev *udev_new(void);
struct udev *udev_unref(struct udev *udev);
struct udev_device *udev_device_new_from_devnum(struct udev *udev, char type, dev_t devnum);
const char *udev_device_get_devpath(struct udev_device *device);
struct udev_device *udev_device_unref(struct udev_device *device);
#endif
