; Minimal MBR boot code written for pA1N K1ll3r: load the active partition's boot sector (LBA) and jump to it.
bits 16
org 0x600
start:  cli
        xor ax, ax
        mov ds, ax
        mov es, ax
        mov ss, ax
        mov sp, 0x7c00
        sti
        cld
        mov si, 0x7c00
        mov di, 0x600
        mov cx, 256
        rep movsw
        jmp 0:main
main:   mov bp, 0x600+446
        mov cx, 4
find:   cmp byte [bp], 0x80
        je load
        add bp, 16
        loop find
        mov si, msg_none
        jmp fail
load:   mov eax, [bp+8]
        mov [dap_lba], eax
        mov si, dap
        mov ah, 0x42            ; extended read, DL = boot drive from BIOS
        int 0x13
        jc readerr
        cmp word [0x7dfe], 0xaa55
        jne readerr
        mov si, bp              ; DS:SI -> partition entry, as VBRs expect
        jmp 0:0x7c00
readerr: mov si, msg_read
fail:   lodsb
        test al, al
        jz halt
        mov ah, 0x0e
        xor bx, bx
        int 0x10
        jmp fail
halt:   hlt
        jmp halt
dap:    db 0x10, 0
        dw 1, 0x7c00, 0
dap_lba: dd 0, 0
msg_none: db "No active partition", 0
msg_read: db "Boot sector read error", 0
