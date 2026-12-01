; sb2tone.asm - sbtone.asm's two tones for an 8-bit Sound Blaster (86Box on
; Burrow, W40-S09): the Sound Blaster 2.0 that fits an 8088's slots knows
; neither the SB16's output rate (41h) nor its C6h transfers, so this sets
; a time constant (40h, 211: 22222 Hz, so 444 and 889 Hz, inside
; checkwav.py's 2 %) and plays with DSP 2.0's auto-init 8-bit DMA (48h
; block size, 1Ch). Otherwise as sbtone.asm: DSP at 220h, 8-bit DMA on
; channel 1 from an auto-init buffer, each block's interrupt acknowledged
; at 22Eh with IRQ 7 masked; the DSP reset at the end. 8086 code only.
; Never leaves the DSP playing or the speaker on.
; Built by the Makefile with nasm -f bin into sb2tone.com.
; Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S09).
        cpu 8086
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
TIME_CONST equ 211              ; 256 - 1000000 / 22222
LOW_PERIOD equ 50               ; 444 Hz at 22222 Hz
HIGH_PERIOD equ 25              ; 889 Hz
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
        mov al, 40h             ; time constant
        call dsp_out
        mov al, TIME_CONST
        call dsp_out
        mov al, 0D1h            ; speaker on
        call dsp_out
        mov al, 48h             ; block size
        call dsp_out
        mov al, (BUF_BYTES - 1) & 0FFh
        call dsp_out
        mov al, (BUF_BYTES - 1) >> 8
        call dsp_out
        mov al, 1Ch             ; 8-bit auto-init output
        call dsp_out
        mov cx, LOW_TICKS
        call wait_ticks
        mov bx, HIGH_PERIOD
        call fill
        mov cx, HIGH_TICKS
        call wait_ticks
        mov al, 0D0h            ; pause 8-bit DMA
        call dsp_out
        mov al, 0D3h            ; speaker off
        call dsp_out
        call dsp_reset          ; DSP 2.0 leaves auto-init only by a reset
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
played  db 'sb2tone: played', 13, 10, '$'
nodsp   db 'sb2tone: no DSP at 220h', 13, 10, '$'
