# Remote desktops from Burrow, and into it

Burrow reaches a Windows PC (or any RDP server) with FreeRDP 3: `xfreerdp` in an X window under dwm, or `sdl-freerdp` full screen on the console with no X. A session can share the clipboard, a folder of Burrow's as a drive, and the remote PC's sound, and can show a single remote program as Burrow windows (RemoteApp). The other way round, Burrow's own desktop is reached from another machine: section 7. This guide is for whoever connects. The wave is [WAVE-49](../04-plan/waves/WAVE-49-rdp.md) and the design ARCHITECTURE.md §7.34; porting notes are in PORTING.md's RDP section.

## 1. What is where

FreeRDP lives on the EMUDATA disk (`build/emu-data.img`, ext2, mounted at `/opt/emu`; `/etc/profile` puts `/opt/emu/bin` in `PATH`). Build it with `make sdl rdp` (after the X and GTK stages); `make run-unix` and `make usb-all` attach the disk.

| Command | What it is |
|---|---|
| `xfreerdp` | FreeRDP's X11 client: a window in dwm, the clipboard, drives, sound, RemoteApp, resizing with the window |
| `sdl-freerdp` | FreeRDP's SDL2 client, through Burrow's `burrowfb` on the console: full screen, keyboard and mouse, no clipboard (RISKS R-27) |

Both take FreeRDP's usual options (`xfreerdp /help`).

## 2. Which Windows accepts RDP

Windows Pro, Enterprise and Education, and Windows Server, run an RDP server; **Windows Home does not** and cannot be reached. On the Windows PC turn on Settings, System, Remote Desktop, and note its name or address (`ipconfig`). Its firewall then lets in TCP port 3389 on private networks.

**Accounts.** RDP signs in with a password. An account that signs in to Windows with a PIN, a face or a fingerprint (Windows Hello) and has "only allow Windows Hello sign-in" turned on has no password RDP can use: turn that setting off, or sign in once with the account's password. A Microsoft account's user name is its e-mail address (`/u:name@example.com`).

## 3. In X

Under `startx`, in st:

```sh
xfreerdp /v:<the PC> /u:<user> /dynamic-resolution +clipboard /drive:home,$HOME /sound
```

- **The password** is asked for on the terminal; never put it on the command line, where `ps` shows it.
- **The certificate.** Windows makes its own certificate, which nothing has signed. The first time, FreeRDP shows its fingerprint and asks whether to trust it: compare it with the PC's (on Windows, `certlm.msc`, Remote Desktop) and answer Y. FreeRDP remembers it in `~/.config/freerdp` and warns and asks again if it ever changes (with no terminal to ask on, it refuses). `/cert:deny` refuses any certificate it does not already know.
- **The window.** With `/dynamic-resolution` the remote desktop follows the window: dwm tiles it, and Windows changes its resolution to match whenever the tile changes (opening another st beside it, say). `/size:1280x800` fixes a size instead; `/f` is full screen (Ctrl+Alt+Enter leaves it).
- **Keys.** dwm's own chords (Alt+Shift+...) stay with dwm unless the session grabs the keyboard; `-grab-keyboard` leaves them to dwm.
- **The clipboard** (`+clipboard`) carries text both ways.
- **A drive** (`/drive:<name>,<directory>`) appears on Windows under This PC as `<name> on <Burrow's name>`; files copied there land in the directory.
- **Sound** (`/sound`) plays through `/dev/dsp`. Under load add `/sound:sys:oss,latency:1000`: FreeRDP drops sound that arrives later than its latency.

## 4. On the console

With no X, `sdl-freerdp` draws on `/dev/fb0` and reads `/dev/input`:

```sh
sdl-freerdp /v:<the PC> /u:<user> /f
```

The console's devices belong to root and the `video` and `input` groups; root adds a user once (`addgroup burrow video; addgroup burrow input`, then a new login), as for SDL games (GAMES.md). A remote desktop smaller than the screen is centred with black around it. Ctrl+Alt+Enter leaves full screen; signing out of Windows, or closing the session, ends it and gives the console back.

## 5. One program: RemoteApp

RemoteApp shows one remote program's windows as Burrow windows, without the remote desktop around them:

```sh
xfreerdp /v:<the PC> /u:<user> /app:program:'||<alias>'
```

The server decides which programs may run this way. Windows Server publishes them through Remote Desktop Services (a RemoteApp collection; `||<alias>` names one). Windows Pro has no tool for it: it runs only programs listed under the registry key `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Terminal Server\TSAppAllowList\Applications` with `fDisabledAllowList` set, which tools such as RemoteApp Tool write. `/app:program:C:\Windows\System32\notepad.exe` names a path where the server allows any program.

Each remote window is an X window whose class is `RAIL:<window id>`. dwm tiles the main windows (and Windows follows when a tile changes the window's size), floats dialogs (`_NET_WM_WINDOW_TYPE_DIALOG`) and windows that belong to another, and leaves menus and tooltips to the program (they are override-redirect windows, drawn where Windows puts them), so no dwm rule is needed. Closing the last window (Alt+Shift+C) closes the program and the session.

## 6. Troubleshooting

| What you see | Why |
|---|---|
| `ERRCONNECT_CONNECT_TRANSPORT_FAILED` at once | nothing answers on port 3389: Remote Desktop is off, the PC is asleep, or its firewall drops the network |
| `ERRCONNECT_LOGON_FAILURE` | the user or password is wrong; or a Windows Hello account without a usable password (section 2) |
| `certificate not trusted` | `/cert:deny` with a PC FreeRDP does not know, or a certificate that changed since FreeRDP trusted it: check why before you remove its line in `~/.config/freerdp/server/` |
| no sound | the session needs `/sound`; another program has `/dev/dsp` open (it takes one opener) |
| `sdl-freerdp` exits at once on the console | the user is not in `video` and `input`, or X is running on the screen |

`/log-level:INFO` (or `DEBUG`) makes FreeRDP say what it is doing; its lines go to standard error.

## 7. Burrow's desktop from another machine

Since W56, root turns this on with `remote-desktop` (on the EMUDATA disk; nothing listens until then):

```sh
remote-desktop on                       # the screen startx shows, for the user burrow
remote-desktop on --headless 1280x800   # a desktop of its own, for a PC with no monitor
remote-desktop status                   # what runs, and the certificate's thumbprint
remote-desktop off
```

It asks for a password of at least 8 characters, used only for this, and keeps a hash of it. `remote-desktop password` changes it. Name a user at the end (`remote-desktop on alice`) for another than burrow; root's desktop is refused.

- **From Windows:** Remote Desktop Connection (`mstsc`), the PC's address, user `burrow` and that password. Windows warns that it cannot verify the certificate, which Burrow made itself: *View certificate*, Details, Thumbprint must be the one `remote-desktop status` shows. The certificate is made at the first start.
- **From Linux or another Burrow:** `xfreerdp /v:<the PC> /u:burrow`.
- **From the machine that runs QEMU:** `make run-unix` forwards port 3390 (`RUN_RDP_FWD`) to it: connect to `localhost:3390`.
- **Without `--headless`** the servers wait until burrow runs `startx`, and share that screen: both sides see and type into the same desktop.
- **From outside your network:** do not open port 3389 to the internet. Bring up a WireGuard tunnel (NETWORKING.md) and connect to Burrow's address in it; `make everyday-demo-smoke` works that way.
- **It lasts** across restarts on an image that boots with `svc` (SANDBOXING.md). On the others, `make run-unix` and the USB sticks among them, it says so and lasts until the machine restarts; the password is kept.

**VNC**, for a client without RDP: `remote-desktop vnc on` prints a password made for it. VNC's own protection is weak, so it answers on Burrow itself only, and ssh carries it: `ssh -L 5900:127.0.0.1:5900 burrow@<the PC>`, then a VNC viewer on `localhost:5900`.

Neither carries sound, the clipboard or folders into Burrow, and the desktop keeps its size whatever the client's window is.

## 8. How it is tested

Tests never reach a Windows PC: the host runs FreeRDP's own shadow server and Burrow's test server `rdptestd` (`user/emu/rdp`, built on FreeRDP's server library, never shipped to Burrow), which draws a known picture, offers clipboard text, asks for a drive's files, plays a tone and serves a RemoteApp with a dialog. `make rdp-smoke` checks certificates, passwords, every channel, resizing and both clients; `make rdp-demo-smoke` is M49's session; `make rdp-bench` times frames and keys. `make remote-smoke` is section 7: the host connects to Burrow over RDP and VNC, types a line at each desktop, and is refused with a wrong password. A real Windows PC is a hand check, in REAL_HARDWARE.md's "A remote desktop".
