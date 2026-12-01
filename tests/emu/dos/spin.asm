; spin.asm - how fast an emulated PC runs (W40-S10, make emu-bench): from
; the edge of a BIOS timer tick, counts blocks of 100 LOOP iterations (an
; ADD, an XOR, the LOOP) until 36 ticks (about 2 s) have passed, then writes
; "spin: N blocks in 36 ticks" to SPIN.TXT in the current directory and to
; the screen. DOSBox Staging runs it with cycles=max, so N follows the
; host's speed (dosbox-bench.sh compares Burrow's with the host's). Plain
; 8086 code; only DOS's file and print calls and the BIOS tick count at
; 0040:006C. Never writes another file.
; Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S10).
cpu 8086
org 100h

TICKS   equ 36
BLOCK   equ 100
TICKOFF equ 046Ch               ; the BIOS's tick count, in segment 0

start:  xor ax, ax
        mov es, ax
        mov bx, [es:TICKOFF]
.edge:  cmp bx, [es:TICKOFF]    ; wait for the next tick to start counting
        je .edge
        mov bx, [es:TICKOFF]
        add bx, TICKS
        xor si, si              ; blocks, low word
        xor di, di              ; blocks, high word
.block: mov cx, BLOCK
.inner: add ax, cx
        xor dx, ax
        loop .inner
        add si, 1
        adc di, 0
        cmp bx, [es:TICKOFF]
        jne .block

; DI:SI to decimal, the digits written backwards from the end of num
        mov bp, numend
        mov cx, 10
.digit: mov ax, di
        xor dx, dx
        div cx                  ; high word / 10
        mov di, ax
        mov ax, si
        div cx                  ; (remainder:low word) / 10
        mov si, ax
        add dl, '0'
        dec bp
        mov [bp], dl
        mov ax, si
        or ax, di
        jnz .digit

; the line: "spin: ", the digits, the rest
        mov di, line
        mov si, pre
        call copy
        mov si, bp
        call copy
        mov si, post
        call copy
        mov byte [di], '$'
        mov dx, line
        mov ah, 09h
        int 21h
        mov ah, 3Ch             ; create SPIN.TXT
        xor cx, cx
        mov dx, fname
        int 21h
        jc .done
        mov bx, ax
        mov cx, di
        sub cx, line            ; the line without its '$'
        mov dx, line
        mov ah, 40h
        int 21h
        mov ah, 3Eh
        int 21h
.done:  mov ax, 4C00h
        int 21h

; copy: the zero-ended string at SI to DI, DI left after it.
; Clobbers AL, SI, DI.
copy:   lodsb
        or al, al
        jz .end
        mov [di], al
        inc di
        jmp copy
.end:   ret

pre     db 'spin: ', 0
post    db ' blocks in 36 ticks', 13, 10, 0
fname   db 'SPIN.TXT', 0
num     times 10 db 0
numend  db 0
line    times 48 db 0
