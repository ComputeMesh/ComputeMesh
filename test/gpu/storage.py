"""A tiny S3 server for tests: list, get and put, over https, without checking keys.

Usage: storage.py FOLDER CERT KEY ADDRESS PORT. Never use it for real data.
"""
import os
import shutil
import ssl
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, unquote, urlsplit
from xml.sax.saxutils import escape

ROOT = os.path.realpath(sys.argv[1])


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def path_of(self, key):
        path = os.path.realpath(os.path.join(ROOT, key))
        return path if path.startswith(ROOT + os.sep) else None

    def answer(self, code, body=b""):
        self.send_response(code)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        url = urlsplit(self.path)
        _, _, key = unquote(url.path).lstrip("/").partition("/")  # the first part is the bucket
        if not key:
            prefix, out = parse_qs(url.query).get("prefix", [""])[0], []
            for folder, _, names in os.walk(ROOT):
                for name in names:
                    path = os.path.join(folder, name)
                    k = os.path.relpath(path, ROOT)
                    if k.startswith(prefix):
                        s = os.stat(path)
                        out.append(f"<Contents><Key>{escape(k)}</Key><Size>{s.st_size}</Size><ETag>{s.st_mtime_ns}</ETag></Contents>")
            return self.answer(200, f"<ListBucketResult>{''.join(sorted(out)[:1000])}</ListBucketResult>".encode())
        path = self.path_of(key)
        if not path or not os.path.isfile(path):
            return self.answer(404)
        with open(path, "rb") as f:
            self.send_response(200)
            self.send_header("Content-Length", str(os.fstat(f.fileno()).st_size))
            self.end_headers()
            shutil.copyfileobj(f, self.wfile, 1 << 20)

    def do_PUT(self):
        _, _, key = unquote(urlsplit(self.path).path).lstrip("/").partition("/")
        path = self.path_of(key)
        if not path or "Content-Length" not in self.headers:
            return self.answer(400)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        left = int(self.headers["Content-Length"])
        with open(path + ".part", "wb") as f:
            while left > 0 and (data := self.rfile.read(min(left, 1 << 20))):
                f.write(data)
                left -= len(data)
        os.replace(path + ".part", path)
        self.answer(200)

    def log_message(self, *_):
        pass


tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
tls.load_cert_chain(sys.argv[2], sys.argv[3])
server = ThreadingHTTPServer((sys.argv[4], int(sys.argv[5])), Handler)
server.socket = tls.wrap_socket(server.socket, server_side=True, do_handshake_on_connect=False)
server.serve_forever()
