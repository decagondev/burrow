; joy.asm - the game port for DOSBox on Burrow (W40-S06): lets 3 s pass
; (a press made before DOSBox's window opened can reach the port as it
; starts), then waits up to 60 s for button 1 of joystick A at port 201h to
; read released and then pressed, then writes what it saw (with the X
; axis's count at that moment) to JOY.TXT and the screen. In dosbox-smoke
; the button is padtest's uinput pad's A, through SDL and DOSBox's game
; port. Never waits longer than its timeout.
; Built by the Makefile with nasm -f bin into joy.com.
; Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S06).
        org 100h
GAME_PORT   equ 201h
BUTTON_A1   equ 10h             ; bit 4: joystick A, button 1 (0 = pressed)
AXIS_AX     equ 01h             ; bit 0: joystick A, X axis one-shot
AXIS_MAX    equ 0FFFFh
TIMEOUT_TICKS equ 1092          ; 60 s at 18.2 ticks a second
SETTLE_TICKS equ 55             ; 3 s
BIOS_SEG    equ 40h
TICKS_OFF   equ 6Ch

start:  mov dx, waiting
        call say
        mov ax, BIOS_SEG
        mov es, ax
        mov bx, [es:TICKS_OFF]
.settle:
        mov ax, [es:TICKS_OFF]
        sub ax, bx
        cmp ax, SETTLE_TICKS
        jb .settle
        mov bx, [es:TICKS_OFF]
.up:    call timed_out              ; first released
        jae .late
        mov dx, GAME_PORT
        in al, dx
        test al, BUTTON_A1
        jz .up
.poll:  call timed_out              ; then pressed
        jae .late
        mov dx, GAME_PORT
        in al, dx
        test al, BUTTON_A1
        jz .pressed
        jmp .poll
.late:  mov si, timeout
        jmp .write
.pressed:
        call axis_x
        mov di, count
        call hex4
        mov si, pressed
.write: mov ah, 3Ch             ; create JOY.TXT
        xor cx, cx
        mov dx, fname
        int 21h
        jc .out
        mov bx, ax
        mov dx, si
        call strlen
        mov ah, 40h
        int 21h
        mov ah, 3Eh
        int 21h
.out:   mov dx, si
        call say
        mov ax, 4C00h
        int 21h

; timed_out: CF clear (jae) once TIMEOUT_TICKS have passed since BX.
; Clobbers AX.
timed_out:
        mov ax, [es:TICKS_OFF]
        sub ax, bx
        cmp ax, TIMEOUT_TICKS
        ret

; axis_x: AX = loops until the X axis's one-shot ends (AXIS_MAX if never).
axis_x: mov dx, GAME_PORT
        out dx, al
        xor cx, cx
.loop:  in al, dx
        test al, AXIS_AX
        jz .end
        inc cx
        cmp cx, AXIS_MAX
        jne .loop
.end:   mov ax, cx
        ret

; hex4: AX as four hex digits at DS:DI. Clobbers AX, BX, CX, DI.
hex4:   mov cx, 4
.digit: rol ax, 4
        mov bx, ax
        and bx, 0Fh
        mov bl, [hexdigits + bx]
        mov [di], bl
        inc di
        loop .digit
        ret

; strlen: CX = length of the '$'-ended string at DS:DX. Clobbers DI, AL.
strlen: mov di, dx
        xor cx, cx
.next:  cmp byte [di], '$'
        je .done
        inc di
        inc cx
        jmp .next
.done:  ret

; say: print the '$'-ended string at DS:DX. Clobbers AH.
say:    mov ah, 09h
        int 21h
        ret

hexdigits db '0123456789abcdef'
fname   db 'JOY.TXT', 0
waiting db 'joy: waiting for button 1', 13, 10, '$'
pressed db 'joy: button 1 pressed, x '
count   db '0000', 13, 10, '$'
timeout db 'joy: timeout', 13, 10, '$'
