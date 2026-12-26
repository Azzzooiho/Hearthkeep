import socket, struct, sys, time
def rcon(cmds, port=27020, pw="trialpass"):
    s = socket.create_connection(("127.0.0.1", port), 10); s.settimeout(15)
    def send(i, t, b): s.sendall(struct.pack("<iii", len(b) + 10, i, t) + b + b"\0\0")
    def read():
        h = b""
        while len(h) < 4:
            c = s.recv(4 - len(h))
            if not c: raise EOFError
            h += c
        n = struct.unpack("<i", h)[0]; b = b""
        while len(b) < n:
            c = s.recv(n - len(b))
            if not c: raise EOFError
            b += c
        return struct.unpack("<ii", b[:8]) + (b[8:-2],)
    send(1, 3, pw.encode()); print("auth", read())
    for i, c in enumerate(cmds, 2):
        t = time.time(); send(i, 2, c.encode())
        try: print("RCON", c, "->", read(), "%.1fs" % (time.time() - t), flush=True)
        except Exception as e: print("RCON", c, "-> ERR", repr(e), "%.1fs" % (time.time() - t)); return
def query(port=27015):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.settimeout(5)
    q = b"\xff\xff\xff\xffTSource Engine Query\0"
    s.sendto(q, ("127.0.0.1", port)); r = s.recv(4096)
    if r[4:5] == b"A": s.sendto(q + r[5:9], ("127.0.0.1", port)); r = s.recv(4096)
    p = r[6:].split(b"\0", 4); print("QUERY", p[:4], "players/max", p[4][2], p[4][3])
if sys.argv[1] == "query": query()
else: rcon(sys.argv[2:])
