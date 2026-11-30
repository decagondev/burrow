; bars.asm - mode 13h colour bars for DOSBox on Burrow (W40-S06): eight
; vertical bars of the default VGA palette's colours, 40 pixels wide, until
; a key is pressed; then text mode again. dosbox-smoke checks the bars by
; pixel. Never touches anything but the screen and the keyboard.
; Built by the Makefile with nasm -f bin into bars.com.
; Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S06).
        org 100h
VGA_SEG    equ 0A000h
ROWS       equ 200
BARS       equ 8
BAR_PIXELS equ 40

start:  mov ax, 0013h           ; 320x200, 256 colours
        int 10h
        mov ax, VGA_SEG
        mov es, ax
        xor di, di
        cld
        mov dx, ROWS
.row:   mov si, colours
        mov bx, BARS
.bar:   lodsb
        mov cx, BAR_PIXELS
        rep stosb
        dec bx
        jnz .bar
        dec dx
        jnz .row
        mov dx, msg             ; a line for the log, in mode 13h's own font
        mov ah, 09h
        int 21h
        xor ah, ah              ; wait for a key
        int 16h
        mov ax, 0003h
        int 10h
        mov dx, done
        mov ah, 09h
        int 21h
        mov ax, 4C00h
        int 21h

colours db 15, 14, 11, 10, 13, 12, 9, 0 ; white yellow cyan green magenta red blue black
msg     db 'bars$'
done    db 'bars: done', 13, 10, '$'
