"""Drive an interactive command through a real pseudo-terminal.
Usage: pty-drive.py '<shell command>' 'expect1=>send1' 'expect2=>send2' ...
Waits for each expected substring in the output, then sends the reply + newline.
Exit code is the command's exit code (or 99 on timeout / missing prompt)."""
import os, pty, select, sys, time

cmd, steps = sys.argv[1], [s.split("=>", 1) for s in sys.argv[2:]]
pid, fd = pty.fork()
if pid == 0:
    os.execvp("sh", ["sh", "-c", cmd])
buf, deadline, i = b"", time.time() + 60, 0
transcript = b""
while True:
    if time.time() > deadline:
        print(transcript.decode(errors="replace")); print("TIMEOUT waiting for: %r" % (steps[i][0] if i < len(steps) else None)); os.kill(pid, 9); sys.exit(99)
    r, _, _ = select.select([fd], [], [], 0.5)
    if r:
        try:
            data = os.read(fd, 4096)
        except OSError:
            break
        if not data:
            break
        buf += data; transcript += data
        while i < len(steps) and steps[i][0].encode() in buf:
            buf = buf.split(steps[i][0].encode(), 1)[1]
            os.write(fd, (steps[i][1] + "\n").encode()); i += 1
_, status = os.waitpid(pid, 0)
print(transcript.decode(errors="replace"))
if i < len(steps):
    print("UNSENT STEPS from: %r" % steps[i][0]); sys.exit(99)
sys.exit(os.waitstatus_to_exitcode(status))
