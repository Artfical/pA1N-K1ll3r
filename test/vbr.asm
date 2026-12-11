; Test boot sector: reports on the serial port that the MBR chainloaded it.
bits 16
org 0x7c00
        xor ax, ax
        mov ds, ax
        mov si, msg
next:   lodsb
        test al, al
        jz done
        mov dx, 0x3f8
        out dx, al
        jmp next
done:   hlt
        jmp done
msg:    db "VBR-REACHED", 10, 0
times 510-($-$$) db 0
dw 0xaa55
