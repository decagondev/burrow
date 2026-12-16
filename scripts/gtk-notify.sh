# gtk-notify.sh - desktop notifications (W50-S04), sourced by
# scripts/gtk-stack.sh once GTK's libraries are in $STAGE: D-Bus 1.16
# (dbus-daemon, dbus-run-session, dbus-send) for a session bus, libnotify's
# notify-send, and dunst, the notification daemon, with libXScrnSaver for
# its idle check; shared under /opt/gtk like the rest. No systemd, no
# system bus is started (the daemon's session.conf is all startx uses), no
# man pages. dunst is D-Bus activated: its service file is in
# /opt/gtk/share/dbus-1/services, which the session bus reads. dunstrc is
# Burrow's (user/gtk/dunstrc). Leaves stamps; never run on its own.
# Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S04).

auto libXScrnSaver libXScrnSaver-1.2.5 --enable-malloc0returnsnull --disable-specs --disable-docs --without-xmlto --without-fop
mes dbus dbus-1.16.6 --localstatedir=/var -Dsystemd=disabled -Dlaunchd=disabled -Dselinux=disabled -Dapparmor=disabled \
  -Dlibaudit=disabled -Dmodular_tests=disabled -Dinstalled_tests=false -Ddoxygen_docs=disabled -Dxml_docs=disabled \
  -Dducktype_docs=disabled -Dqt_help=disabled -Dsession_socket_dir=/tmp -Druntime_dir=/run
mes libnotify libnotify-0.8.9 -Dtests=false -Dintrospection=disabled -Dman=false -Dgtk_doc=false -Ddocbook_docs=disabled
mes dunst dunst-1.13.2 -Dwayland=disabled -Dx11=enabled -Dsystemd=disabled -Ddunstify=enabled -Dcompletions=false -Ddocs=disabled
mkdir -p "$STAGE$P/etc/xdg/dunst" && cp "$ROOT/user/gtk/dunstrc" "$STAGE$P/etc/xdg/dunst/dunstrc"
