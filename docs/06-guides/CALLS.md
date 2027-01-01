# Chat and calls

Slack, Microsoft Teams, Google Meet, Discord and Zoom all have a web page that does most of what their desktop programs do. On Burrow they run in Alpine's Firefox ([ALPINE.md](ALPINE.md)), with sound, a microphone, a webcam and your screen to show. This guide is from an empty desktop to a call. The wave that made it is [WAVE-60](../04-plan/waves/WAVE-60-chat-and-calls.md).

## Setting up, once

As an ordinary user in dwm, with the podman disk (`/opt/pod`) and a network:

```sh
burrow-apk create
burrow-apk add firefox-esr font-dejavu dbus dunst libnotify
burrow-apk webapp slack https://app.slack.com/client
burrow-apk webapp teams https://teams.microsoft.com/v2/
burrow-apk webapp meet https://meet.google.com/
```

Each `webapp` line makes a program: press Alt+P, type `slack`, press Enter. It opens in a window of its own, without tabs and address bar, and stays signed in. `dunst` shows its notifications on the desktop. `BURROW_APK_NAME` and everything else about the container is in [ALPINE.md](ALPINE.md).

| Key | in a web app |
|---|---|
| Ctrl+L | shows the address bar; it goes when you click the page |
| F5 | loads the page again |
| Alt+Shift+C | closes the window (dwm) |
| Alt+1 to 9, Alt+Shift+1 to 9 | dwm's desks: look at another, or put the window there |

A link that opens a second page brings the tabs back until it is closed.

## The microphone, the headset and the webcam

Nothing has to be chosen in Burrow. What is plugged in is used:

```mermaid
flowchart LR
    F["Firefox and other programs"] --> D["/dev/dsp<br/>mixed in the kernel"]
    D --> H["USB headset<br/>while it is plugged in"]
    D -.->|"when it is pulled out"| B["the built-in card<br/>AC'97 or HD Audio"]
    W["USB webcam"] --> V["/dev/video0"] --> F
```

- **A USB headset, speaker or microphone** takes over from the built-in card as soon as it is plugged in, playing and recording each by itself, and gives back when it is pulled out. Programs notice nothing but a short gap, so it may happen in the middle of a call.
- **A USB webcam** is `/dev/video0` while it is plugged in. Any that follows the USB video class works, which is nearly every one; no driver is needed. Its microphone is preferred to the built-in card's, and a headset's to both.
- The page asks the first time it wants either, and Firefox remembers if you tick the box. Pages must be `https://`; Firefox gives neither to others.

Try them without a call first:

```sh
rec /tmp/me.wav 3           # record three seconds; it says how loud they were
cam                         # what the webcam can do
```

`man rec`, `man cam`, `man dsp` and `man video` have the rest. You must be in the groups `audio` and `camera`; burrow is.

## Showing the screen

When the page offers to share the screen, Firefox asks which window, or the entire screen. The list has every window on the desk; under it is a small picture of the one chosen.

## What to expect

There is no graphics driver that codes video, so the processor does it all. A graphics card Burrow can draw with makes a call no lighter ([GRAPHICS.md](GRAPHICS.md)).

Measured with a 640x480 webcam in one call with one other end, on the project's test machine (a laptop, Burrow in QEMU with KVM):

| CPUs given to Burrow | sent, pictures a second | received, pictures a second | CPUs busy |
|---|---|---|---|
| 4 | 24 | 30 | 90 % |
| 2 | 23 | 30 | 100 % |
| 1 | 3 | 5 | 100 % |

So two CPUs are the least for a video call; on one, a call with sound alone is fine. The whole screen goes at 4 to 13 pictures a second, enough for a document and not for a film; one window goes faster. Nothing was lost on the way in any of them but the last. More people in a call means more pictures to decode, which was not measured.

If a call is heavy, turn off the pictures of the others in the page, or your own background effects, which cost most.

## What was tried, and what was not

The sign-in pages of Slack, Teams, Meet, Zoom and Discord were opened on Burrow in this Firefox (ALPINE.md has the table). What is behind them takes an account, so it is tried by hand. What they are built on is tested on every change against a host of the project's own: messages, emoji, files and notifications (`make chat-smoke`), WebRTC with sound both ways (`call-smoke`) and with the camera, the screen and one window (`video-call-smoke`), a page as a program (`webapp-smoke`), and a whole morning of it (`calls-demo-smoke`).

The headsets and webcams in those tests are programs that speak USB with the descriptors of real devices (a Razer headset, Khadas speakers, a Logitech C920). If a real one does not work, `dmesg` has a line about it when it is plugged in, and that line is what a bug report needs.

## Not here

- The desktop programs of Slack, Teams, Zoom and Discord. They are built for glibc and Electron; the pages do the same work.
- Bluetooth headsets.
