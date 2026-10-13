import math
import struct

S = 32
px = bytearray()
for y in range(S):
    for x in range(S):
        dx = x - 15.5
        dy = y - 15.5
        r = math.hypot(dx, dy)
        if r <= 15:
            a = 255
            if r <= 6:
                b, g, rr = 255, 255, 255
            else:
                t = (r - 6) / 9
                rr = int(40 + 30 * t)
                g = int(110 - 50 * t)
                b = int(230 - 60 * t)
            px += bytes([b, g, rr, a])
        else:
            px += bytes([0, 0, 0, 0])

xor = bytes(px)
andmask = bytes((S // 8) * S)
bih = struct.pack('<IiiHHIIiiII', 40, S, S * 2, 1, 32, 0, len(xor) + len(andmask), 0, 0, 0, 0)
img = bih + xor + andmask
ico = struct.pack('<HHH', 0, 1, 1) + struct.pack('<BBBBHHII', S, S, 0, 0, 1, 32, len(img), 22) + img
with open('icon.ico', 'wb') as f:
    f.write(ico)
print('icon.ico written:', len(ico), 'bytes')
