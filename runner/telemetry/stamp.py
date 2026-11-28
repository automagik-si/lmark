#!/usr/bin/env python3
"""stamp.py OUT -- CMD...: run CMD and write each line of its stdout to OUT as '<host epoch> <line>'.

CMD inherits this process's stdin, so closing the pipe that feeds stamp.py ends CMD (the remote side of every
collector exits on stdin EOF). Exits when CMD's stdout ends. Standard library only."""
import subprocess
import sys
import time


def main():
    if len(sys.argv) < 4 or sys.argv[2] != "--":
        sys.exit("usage: stamp.py OUT -- CMD...")
    out, cmd = sys.argv[1], sys.argv[3:]
    with open(out, "ab", buffering=0) as f:
        p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        for line in p.stdout:
            f.write(b"%.3f " % time.time() + line.rstrip(b"\r\n") + b"\n")
        rc = p.wait()
        f.write(b"%.3f ##lmark stream-end rc=%d\n" % (time.time(), rc))


if __name__ == "__main__":
    main()
