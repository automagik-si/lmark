#!/usr/bin/env python3
"""Loopback-only HTTP/1.1 fixtures for the jailed record/1 control."""

import gzip
import http.client
import json
import os
import socketserver
import sys
from pathlib import Path

PADDING = b": synthetic padding\r\n\r\n" * 900
FRAME = (
    b'data: {"object":"chat.completion.chunk","model":"mock-returned-alias",'
    b'"choices":[{"delta":{"content":"fixture"}}]}\r\n\r\n'
)
USAGE = (
    b'data: {"object":"chat.completion.chunk","model":"mock-returned-alias",'
    b'"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}\r\n\r\n'
)
STREAM = PADDING + FRAME + USAGE + b"data: [DONE]\r\n\r\n"
PREFIX = FRAME + b"data: interrupted"
ERROR = b'{"error":{"message":"synthetic retry","type":"overloaded"}}'
CANARIES = {
    "Authorization": "w14-dummy-authorization",
    "Proxy-Authorization": "w14-dummy-proxy",
    "X-API-Key": "w14-dummy-api-key",
    "Cookie": "w14-dummy-cookie",
    "Set-Cookie": "w14-dummy-set-cookie",
    "X-Trailer": "w14-dummy-trailer",
}
QUERY = "w14-dummy-query"
POST = "/v1/chat/completions"


def request_body(attempt):
    return json.dumps({"model": "mock-requested-id", "stream": True,
                       "messages": [{"role": "user", "content": f"fixture {attempt}"}]}).encode()


class Handler(socketserver.StreamRequestHandler):
    def handle(self):
        self.connection.settimeout(5)
        first = self.rfile.readline()
        if not first:
            return
        method, route, _ = first.decode("ascii").split()
        headers = {}
        for line in iter(self.rfile.readline, b""):
            if line == b"\r\n":
                break
            k, v = line.decode("ascii").split(":", 1)
            headers[k.lower()] = v.strip()
        if headers.get("transfer-encoding") == "chunked":
            while (size := int(self.rfile.readline(), 16)):
                self.rfile.read(size + 2)
            for line in iter(self.rfile.readline, b""):
                if line == b"\r\n":
                    break
        else:
            self.rfile.read(int(headers.get("content-length", "0")))
        content_headers = (
            f"Set-Cookie: {CANARIES['Set-Cookie']}\r\n"
            f"X-API-Key: {CANARIES['X-API-Key']}\r\n"
            f"Proxy-Authorization: {CANARIES['Proxy-Authorization']}\r\n"
        )
        if method == "GET" and route == "/v1/models":
            status, data = 200, b'{"data":[{"id":"mock-returned-alias"}]}'
        elif headers.get("x-test-attempt") == "1":
            status, data = 429, ERROR
        elif headers.get("x-test-attempt") == "2":
            compressed = gzip.compress(STREAM, mtime=0)
            self.wfile.write(
                ("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n"
                 "Content-Encoding: gzip\r\nTransfer-Encoding: chunked\r\n"
                 f"Trailer: X-Trailer\r\nConnection: close\r\n{content_headers}\r\n").encode()
            )
            for start in range(0, len(compressed), 17):
                part = compressed[start: start + 17]
                self.wfile.write(f"{len(part):x}\r\n".encode() + part + b"\r\n")
            self.wfile.write(f"0\r\nX-Trailer: {CANARIES['X-Trailer']}\r\n\r\n".encode())
            return
        elif headers.get("x-test-attempt") == "3":
            self.wfile.write(
                ("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n"
                 f"Content-Length: {len(PREFIX)+80}\r\nConnection: close\r\n{content_headers}\r\n").encode()
                + PREFIX
            )
            return
        else:
            status, data = 404, b""
        self.wfile.write(
            (f"HTTP/1.1 {status} result\r\nContent-Type: application/json\r\n"
             f"Content-Length: {len(data)}\r\nConnection: close\r\n{content_headers}\r\n").encode() + data
        )


def upstream():
    for port in range(18600, 18700):
        try:
            server = socketserver.ThreadingTCPServer(("127.0.0.1", port), Handler)
            break
        except OSError:
            continue
    else:
        raise SystemExit("no mock upstream port in 18600–18699")
    with server:
        print(port, flush=True)
        server.serve_forever()


def client(port, forbidden):
    for path in forbidden:
        assert not os.access(path, os.R_OK), "private record path was accessible"
    for attempt in range(1, 4):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        headers = {
            **{k: v for k, v in CANARIES.items() if k != "X-Trailer"},
            "Content-Type": "application/json",
            "X-Test-Attempt": str(attempt),
        }
        body = request_body(attempt)
        if attempt == 2:
            conn.putrequest("POST", f"{POST}?dummy={QUERY}")
            for k, v in headers.items():
                conn.putheader(k, v)
            conn.putheader("Transfer-Encoding", "chunked")
            conn.putheader("Trailer", "X-Trailer")
            conn.endheaders()
            conn.send(f"{len(body):x}\r\n".encode() + body +
                      f"\r\n0\r\nX-Trailer: {CANARIES['X-Trailer']}\r\n\r\n".encode())
        else:
            conn.request("POST", f"{POST}?dummy={QUERY}", body, headers)
        r = conn.getresponse()
        assert r.status == (429 if attempt == 1 else 200), "unexpected mock status"
        try:
            got = r.read()
        except http.client.IncompleteRead as err:
            assert attempt == 3 and err.partial == PREFIX, "wrong interrupted prefix"
        else:
            assert attempt != 3, "interrupted stream looked complete"
            assert (got == ERROR if attempt == 1 else gzip.decompress(got) == STREAM), "wrong mock body"
        conn.close()
    print("mock client passed", flush=True)


def app():
    Path("lmark.json").write_text(json.dumps({
        "install": "true", "build": "true", "test": "true",
        "serve": "python3 -m http.server 18100 --bind 127.0.0.1",
        "port": 18100, "entry": "/index.html",
    }))
    Path("index.html").write_text("<!doctype html><title>record/1 private control</title>")


if __name__ == "__main__":
    mode, *args = sys.argv[1:]
    if mode == "upstream":
        upstream()
    elif mode == "client":
        client(int(args[0]), args[1:])
    elif mode == "app":
        app()
    else:
        raise SystemExit("unknown control mode")
