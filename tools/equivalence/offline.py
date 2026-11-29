"""Run coding fixtures with a pinned CPython, no network or host files."""
import ctypes
import errno
import os
from pathlib import Path
import resource
import shutil
import subprocess
import sys
import tempfile

PYTHON = "/usr/bin/python3.12"
STDLIB = "/usr/lib/python3.12"
UID = 65534
TEST_MARKER = "w38: all assertions executed"
DENY = 0x00050000 | errno.EPERM
ALLOW = 0x7FFF0000

# Load this in the parent, before chrooting. Only stdin, stdout and stderr
# are inherited, and all other host file descriptors close before exec.
SECCOMP = ctypes.CDLL("libseccomp.so.2", use_errno=True)
SECCOMP.seccomp_init.argtypes = [ctypes.c_uint32]
SECCOMP.seccomp_init.restype = ctypes.c_void_p
SECCOMP.seccomp_rule_add.argtypes = [ctypes.c_void_p, ctypes.c_uint32, ctypes.c_int, ctypes.c_uint]
SECCOMP.seccomp_syscall_resolve_name.argtypes = [ctypes.c_char_p]
SECCOMP.seccomp_load.argtypes = [ctypes.c_void_p]
SECCOMP.seccomp_release.argtypes = [ctypes.c_void_p]


def install(root):
    root.mkdir(mode=0o755)
    paths = {PYTHON}
    ldd = subprocess.check_output(["ldd", PYTHON], text=True)
    for line in ldd.splitlines():
        paths.update(word for word in line.split() if word.startswith("/"))
    for path in paths:
        destination = root / path.lstrip("/")
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(path, destination)
        destination.chmod(0o755)
    shutil.copytree(STDLIB, root / STDLIB.lstrip("/"), ignore=shutil.ignore_patterns(
        "__pycache__", "test", "tests", "site-packages", "dist-packages", "ensurepip"))
    # stdlib native modules may depend on additional host shared objects.
    for extension in (root / STDLIB.lstrip("/") / "lib-dynload").glob("*.so"):
        for line in subprocess.check_output(["ldd", extension], text=True).splitlines():
            for path in (word for word in line.split() if word.startswith("/")):
                destination = root / path.lstrip("/")
                if not destination.exists():
                    destination.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copyfile(path, destination)
                    destination.chmod(0o755)


class Interpreter:
    def __init__(self, root):
        self.root = root

    def enter(self):
        os.chroot(self.root)
        os.chdir("/")
        os.setgroups([])
        os.setgid(UID)
        os.setuid(UID)
        resource.setrlimit(resource.RLIMIT_CPU, (2, 3))
        resource.setrlimit(resource.RLIMIT_AS, (256 << 20, 256 << 20))
        resource.setrlimit(resource.RLIMIT_FSIZE, (64 << 10, 64 << 10))
        resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
        ctx = SECCOMP.seccomp_init(ALLOW)
        if not ctx:
            raise RuntimeError("seccomp_init failed")
        try:
            for name in (b"socket", b"socketpair", b"io_uring_setup", b"clone", b"clone3", b"fork", b"vfork"):
                number = SECCOMP.seccomp_syscall_resolve_name(name)
                if number < 0 or SECCOMP.seccomp_rule_add(ctx, DENY, number, 0) != 0:
                    raise RuntimeError(f"seccomp cannot restrict {name!r}")
            if SECCOMP.seccomp_load(ctx) != 0:
                raise RuntimeError("seccomp_load failed")
        finally:
            SECCOMP.seccomp_release(ctx)

    def run(self, script):
        with tempfile.TemporaryFile() as out, tempfile.TemporaryFile() as err:
            try:
                run = subprocess.run(
                    [PYTHON, "-I", "-B", "-S", "-"], input=script.encode(), timeout=8,
                    stdout=out, stderr=err, env={"LC_ALL": "C.UTF-8"}, preexec_fn=self.enter,
                )
                status = run.returncode
            except subprocess.TimeoutExpired:
                status = 124
            out.seek(0)
            err.seek(0)
            return status, out.read().decode(errors="replace"), err.read().decode(errors="replace")

    def verify(self):
        status, stdout, stderr = self.run("""
import os, socket, sys
assert os.getuid() == 65534 and os.getgid() == 65534
assert sys.version_info[:2] == (3, 12)
assert not os.path.exists('/proc') and not os.path.exists('/models')
for call in (socket.socket, os.fork, lambda: open('/created', 'w')):
    try:
        call()
    except PermissionError:
        continue
    raise AssertionError(f"isolation failure: {call}")
print(sys.version.split()[0])
""")
        if status != 0 or not stdout.strip() or stderr:
            raise ValueError(f"offline interpreter preflight failed ({status}): {stderr}")
        return stdout.strip()

    def check(self, code, tests, name):
        script = (f"solution = {{}}\nexec(compile({code!r}, 'solution.py', 'exec'), solution)\n"
                  f"test = {{}}\nexec(compile({tests!r}, 'tests.py', 'exec'), test)\n"
                  f"test['check'](solution[{name!r}])\nprint({TEST_MARKER!r})\n")
        status, stdout, stderr = self.run(script)
        passed = status == 0 and stdout.splitlines()[-1:] == [TEST_MARKER]
        return {"exit_status": status, "stdout": stdout, "stderr": stderr, "passed": passed}


if __name__ == "__main__":
    action, directory = sys.argv[1:]
    root = Path(directory)
    if action == "install":
        install(root)
    elif action != "verify":
        sys.exit("usage: offline.py install|verify <root>")
    print(Interpreter(root).verify())
