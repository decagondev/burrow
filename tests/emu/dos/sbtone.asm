; sbtone.asm - a Sound Blaster 16 tone for DOSBox on Burrow (W40-S06):
; user/tone.c's two tones through the DSP at 220h and 8-bit DMA on
; channel 1: 440 Hz for about 1.4 s, then 880 Hz for about 0.8 s, unsigned
; mono square waves at 22050 Hz from an auto-init buffer, polled (each
; block's interrupt acknowledged at 22Eh with IRQ 7 masked). dosbox-smoke
; records them with QEMU's wav audiodev and checkwav.py's tone mode
; measures them. Never leaves the DSP playing or the speaker on.
; Built by the Makefile with nasm -f bin into sbtone.com.
; Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S06).
        org 100h
SB_RESET   equ 226h
SB_READ    equ 22Ah
SB_WRITE   equ 22Ch             ; also its status: bit 7 set = busy
SB_STATUS  equ 22Eh             ; bit 7 set = data ready; a read acks an 8-bit IRQ
SB_READY   equ 0AAh
DMA_MASK   equ 0Ah
DMA_MODE   equ 0Bh
DMA_FLIP   equ 0Ch
DMA1_ADDR  equ 02h
DMA1_COUNT equ 03h
DMA1_PAGE  equ 83h
DMA1_SET   equ 05h              ; mask channel 1
DMA1_CLEAR equ 01h              ; unmask channel 1
DMA1_PLAY  equ 59h              ; single, auto-init, memory to device, channel 1
PIC_MASK   equ 21h
IRQ7_BIT   equ 80h
BUF_SEG    equ 5000h            ; linear 50000h: page 5, offset 0, in no 64 KiB crossing
BUF_PAGE   equ 5
BUF_BYTES  equ 4400             ; 88 periods of 440 Hz, 176 of 880 Hz
RATE_HI    equ 56h              ; 22050 Hz
RATE_LO    equ 22h
LOW_PERIOD equ 50               ; 441 Hz at 22050 Hz
HIGH_PERIOD equ 25              ; 882 Hz
LOW_TICKS  equ 26               ; about 1.4 s at 18.2 ticks a second
HIGH_TICKS equ 15               ; about 0.8 s
BIOS_SEG   equ 40h
TICKS_OFF  equ 6Ch

start:  call dsp_reset
        jc .nodsp
        in al, PIC_MASK
        mov [oldmask], al
        or al, IRQ7_BIT
        out PIC_MASK, al
        mov bx, LOW_PERIOD
        call fill
        call dma_start
        mov al, 41h             ; output rate
        call dsp_out
        mov al, RATE_HI
        call dsp_out
        mov al, RATE_LO
        call dsp_out
        mov al, 0D1h            ; speaker on
        call dsp_out
        mov al, 0C6h            ; 8-bit, output, auto-init, FIFO
        call dsp_out
        xor al, al              ; mono, unsigned
        call dsp_out
        mov al, (BUF_BYTES - 1) & 0FFh
        call dsp_out
        mov al, (BUF_BYTES - 1) >> 8
        call dsp_out
        mov cx, LOW_TICKS
        call wait_ticks
        mov bx, HIGH_PERIOD
        call fill
        mov cx, HIGH_TICKS
        call wait_ticks
        mov al, 0D0h            ; pause 8-bit DMA
        call dsp_out
        mov al, 0DAh            ; leave auto-init
        call dsp_out
        mov al, 0D3h            ; speaker off
        call dsp_out
        mov al, DMA1_SET
        out DMA_MASK, al
        mov dx, SB_STATUS
        in al, dx
        mov al, [oldmask]
        out PIC_MASK, al
        mov dx, played
        jmp .out
.nodsp: mov dx, nodsp
.out:   mov ah, 09h
        int 21h
        mov ax, 4C00h
        int 21h

; dsp_reset: CF set if no DSP answers at 220h. Clobbers AX, CX, DX.
dsp_reset:
        mov dx, SB_RESET
        mov al, 1
        out dx, al
        mov cx, 100
.hold:  in al, dx
        loop .hold
        xor al, al
        out dx, al
        mov cx, 0FFFFh
.wait:  mov dx, SB_STATUS
        in al, dx
        test al, 80h
        jnz .read
        loop .wait
        stc
        ret
.read:  mov dx, SB_READ
        in al, dx
        cmp al, SB_READY
        je .ok
        stc
        ret
.ok:    clc
        ret

; dsp_out: write AL to the DSP. Clobbers DX, AH.
dsp_out:
        mov ah, al
        mov dx, SB_WRITE
.busy:  in al, dx
        test al, 80h
        jnz .busy
        mov al, ah
        out dx, al
        ret

; fill: BUF_SEG:0 with a square wave of BX samples a period: high for
; the first BX/2 of each. Clobbers AX, CX, DX, SI, DI, ES.
fill:   mov ax, BUF_SEG
        mov es, ax
        xor di, di
        mov cx, BUF_BYTES
        mov si, bx
        shr si, 1               ; samples high
        xor dx, dx              ; place in the period
.next:  mov al, 0C0h
        cmp dx, si
        jb .put
        mov al, 40h
.put:   stosb
        inc dx
        cmp dx, bx
        jb .same
        xor dx, dx
.same:  loop .next
        ret

; dma_start: channel 1 reads the buffer over and over. Clobbers AL.
dma_start:
        mov al, DMA1_SET
        out DMA_MASK, al
        xor al, al
        out DMA_FLIP, al
        mov al, DMA1_PLAY
        out DMA_MODE, al
        xor al, al
        out DMA1_ADDR, al
        out DMA1_ADDR, al
        mov al, BUF_PAGE
        out DMA1_PAGE, al
        mov al, (BUF_BYTES - 1) & 0FFh
        out DMA1_COUNT, al
        mov al, (BUF_BYTES - 1) >> 8
        out DMA1_COUNT, al
        mov al, DMA1_CLEAR
        out DMA_MASK, al
        ret

; wait_ticks: CX BIOS ticks, acknowledging the DSP's block interrupts.
; Clobbers AX, BX, DX, ES.
wait_ticks:
        mov ax, BIOS_SEG
        mov es, ax
        mov bx, [es:TICKS_OFF]
.loop:  mov dx, SB_STATUS
        in al, dx
        mov ax, [es:TICKS_OFF]
        sub ax, bx
        cmp ax, cx
        jb .loop
        ret

oldmask db 0
played  db 'sbtone: played', 13, 10, '$'
nodsp   db 'sbtone: no DSP at 220h', 13, 10, '$'
