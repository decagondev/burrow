/* udevstub.c - libudev for a system with no udev (W32-S01): udev_new()
 * answers NULL, which xf86-input-evdev takes as "not a virtual device";
 * the rest accept NULL. Linked into evdev_drv.so; never into anything
 * that needs real device discovery. Docs: docs/04-plan/waves/WAVE-32-gtk.md. */
#include "libudev.h"
#include <stddef.h>

struct udev *udev_new(void) { return NULL; }
struct udev *udev_unref(struct udev *udev) { (void)udev; return NULL; }

struct udev_device *udev_device_new_from_devnum(struct udev *udev, char type, dev_t devnum)
{
	(void)udev; (void)type; (void)devnum;
	return NULL;
}

const char *udev_device_get_devpath(struct udev_device *device) { (void)device; return NULL; }
struct udev_device *udev_device_unref(struct udev_device *device) { (void)device; return NULL; }
