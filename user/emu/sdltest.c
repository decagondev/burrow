/* sdltest.c - SDL2 on Burrow (W40-S01): a 640x400 window filled with a
 * known pattern, keys and clicks echoed, a 440 Hz tone through SDL's audio.
 * Prints "sdltest: video <driver> audio <driver>" when its window is up,
 * "sdltest: key <name>" for each key, "sdltest: click <x> <y>" for each
 * left click (the click also moves the red square there, so a pixel check
 * can see it), "sdltest: tone done" when the tone has played, and
 * "sdltest: bye" on q or a window close. Since W40-S03 it opens each game
 * controller SDL finds ("sdltest: pad <name>") and echoes its buttons
 * ("sdltest: pad button a") and its sticks past half way ("sdltest: pad
 * axis leftx +"), which also move the square. With SDLTEST_GL set (W40-S05)
 * it draws through SDL's OpenGL renderer and says which ("sdltest: renderer
 * opengl"); the pixels are the same. Must never depend on a driver: it
 * runs on X11, on the console (burrowfb, S02) and on the host's Xvfb for
 * the census. Built by scripts/sdl-libs.sh against the staged SDL.
 * Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S01). */
#include <SDL.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

enum { WIDTH = 640, HEIGHT = 400, SQUARE = 120, TONE_HZ = 440, RATE_HZ = 48000, TONE_MS = 1500 };

static Uint32 g_samples_left;
static double g_phase;

static void tone(void *user, Uint8 *stream, int len_bytes)
{
    (void)user;
    Sint16 *out = (Sint16 *)stream;
    int frames = len_bytes / 4;
    for (int i = 0; i < frames; i++) {
        Sint16 v = 0;
        if (g_samples_left > 0) {
            v = (Sint16)(12000 * sin(g_phase));
            g_phase += 2 * M_PI * TONE_HZ / RATE_HZ;
            g_samples_left--;
        }
        out[2 * i] = out[2 * i + 1] = v;
    }
}

static void draw(SDL_Renderer *r, int sx, int sy)
{
    SDL_SetRenderDrawColor(r, 0x20, 0x30, 0x60, 0xff); /* #203060 background */
    SDL_RenderClear(r);
    SDL_Rect bar = {0, HEIGHT - 40, WIDTH, 40};
    SDL_SetRenderDrawColor(r, 0x30, 0xc0, 0x40, 0xff); /* #30c040 bar at the bottom */
    SDL_RenderFillRect(r, &bar);
    SDL_Rect sq = {sx, sy, SQUARE, SQUARE};
    SDL_SetRenderDrawColor(r, 0xe0, 0x20, 0x20, 0xff); /* #e02020 square */
    SDL_RenderFillRect(r, &sq);
    SDL_RenderPresent(r);
}

static SDL_AudioDeviceID open_tone(void)
{
    SDL_AudioSpec want, have;
    memset(&want, 0, sizeof want);
    want.freq = RATE_HZ;
    want.format = AUDIO_S16SYS;
    want.channels = 2;
    want.samples = 1024;
    want.callback = tone;
    SDL_AudioDeviceID dev = SDL_OpenAudioDevice(NULL, 0, &want, &have, 0);
    if (dev == 0) {
        printf("sdltest: no audio (%s)\n", SDL_GetError());
        return 0;
    }
    g_samples_left = RATE_HZ * TONE_MS / 1000;
    SDL_PauseAudioDevice(dev, 0);
    return dev;
}

int main(int argc, char **argv)
{
    (void)argc;
    (void)argv;
    if (SDL_Init(SDL_INIT_VIDEO | SDL_INIT_AUDIO | SDL_INIT_GAMECONTROLLER) != 0) {
        printf("sdltest: SDL_Init failed: %s\n", SDL_GetError());
        return 1;
    }
    int gl = getenv("SDLTEST_GL") != NULL; /* W40-S05: draw through SDL's OpenGL renderer (Mesa) */
    SDL_Window *w = SDL_CreateWindow("sdltest", SDL_WINDOWPOS_UNDEFINED, SDL_WINDOWPOS_UNDEFINED, WIDTH, HEIGHT,
                                     gl ? SDL_WINDOW_OPENGL : 0);
    SDL_Renderer *r = w ? SDL_CreateRenderer(w, -1, gl ? SDL_RENDERER_ACCELERATED : SDL_RENDERER_SOFTWARE) : NULL;
    if (!r) {
        printf("sdltest: no window: %s\n", SDL_GetError());
        return 1;
    }
    int sx = 100, sy = 100;
    draw(r, sx, sy);
    SDL_AudioDeviceID dev = open_tone();
    printf("sdltest: video %s audio %s\n", SDL_GetCurrentVideoDriver(), dev ? SDL_GetCurrentAudioDriver() : "none");
    if (gl) {
        SDL_RendererInfo info;
        SDL_GetRendererInfo(r, &info);
        printf("sdltest: renderer %s\n", info.name);
    }
    fflush(stdout);
    int told = 0, running = 1, axis_dir[SDL_CONTROLLER_AXIS_MAX] = { 0 };
    while (running) {
        SDL_Event e;
        while (SDL_WaitEventTimeout(&e, 50)) {
            if (e.type == SDL_QUIT) {
                running = 0;
            } else if (e.type == SDL_KEYDOWN) {
                printf("sdltest: key %s\n", SDL_GetKeyName(e.key.keysym.sym));
                if (e.key.keysym.sym == SDLK_q)
                    running = 0;
            } else if (e.type == SDL_MOUSEBUTTONDOWN && e.button.button == SDL_BUTTON_LEFT) {
                printf("sdltest: click %d %d\n", e.button.x, e.button.y);
                sx = e.button.x;
                sy = e.button.y;
            } else if (e.type == SDL_CONTROLLERDEVICEADDED) {
                SDL_GameController *c = SDL_GameControllerOpen(e.cdevice.which);
                printf("sdltest: pad %s\n", c ? SDL_GameControllerName(c) : SDL_GetError());
            } else if (e.type == SDL_CONTROLLERBUTTONDOWN) {
                printf("sdltest: pad button %s\n", SDL_GameControllerGetStringForButton(e.cbutton.button));
                sx += 40;
            } else if (e.type == SDL_CONTROLLERAXISMOTION && e.caxis.axis < SDL_CONTROLLER_AXIS_MAX) {
                int dir = e.caxis.value > 16000 ? 1 : e.caxis.value < -16000 ? -1 : 0;
                if (dir == axis_dir[e.caxis.axis])
                    continue;
                axis_dir[e.caxis.axis] = dir;
                if (dir == 0)
                    continue;
                printf("sdltest: pad axis %s %c\n", SDL_GameControllerGetStringForAxis(e.caxis.axis), dir > 0 ? '+' : '-');
                sy += 40 * dir;
            } else if (e.type == SDL_WINDOWEVENT && e.window.event == SDL_WINDOWEVENT_EXPOSED) {
                /* redrawn below */
            } else {
                continue;
            }
            fflush(stdout);
            draw(r, sx, sy);
        }
        if (dev && !told && g_samples_left == 0) {
            told = 1;
            printf("sdltest: tone done\n");
            fflush(stdout);
        }
    }
    if (dev)
        SDL_CloseAudioDevice(dev);
    printf("sdltest: bye\n");
    SDL_Quit();
    return 0;
}
