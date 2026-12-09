"""Backend de prueba para los tests del contenedor (plan §7, nivel 3).

Solo biblioteca estándar. Escucha en el puerto 8000 y, para cualquier pedido, responde
en JSON lo que recibió: método, ruta, query (cruda, tal como llegó) y cuerpo.

Rutas especiales:
- POST .../reviews       → 202 con message_id y el eco (como el backend real, N4).
- /api/__503             → 503 con Retry-After: 5 y un error de 03 §4.1 (N5).
- /api/__404             → 404 con un error de 03 §4.1.
- /api/__502             → 502 propio del backend: nginx no lo tiene que convertir en su 503.
"""

import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# Cuerpos fijos: run.sh los compara byte a byte con lo que recibe por nginx.
BODY_503 = '{"error":{"code":"not_ready","message":"stub not ready","details":{"state":"curation_started"}}}'
BODY_404 = '{"error":{"code":"not_found","message":"stub not found","details":null}}'
BODY_502 = '{"error":{"code":"internal_error","message":"stub bad gateway","details":null}}'


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    server_version = "stub-backend"

    def _read_body(self) -> bytes:
        if self.headers.get("Transfer-Encoding", "").lower() == "chunked":
            chunks = []
            while True:
                size = int(self.rfile.readline().split(b";")[0].strip(), 16)
                if size == 0:
                    self.rfile.readline()
                    break
                chunks.append(self.rfile.read(size))
                self.rfile.readline()
            return b"".join(chunks)
        length = int(self.headers.get("Content-Length") or 0)
        return self.rfile.read(length) if length else b""

    def _send(self, status: int, body: str, extra_headers: dict[str, str] | None = None) -> None:
        data = body.encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        for name, value in (extra_headers or {}).items():
            self.send_header(name, value)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def _handle(self) -> None:
        body = self._read_body()
        path, _, query = self.path.partition("?")

        if path == "/api/__503":
            self._send(503, BODY_503, {"Retry-After": "5"})
            return
        if path == "/api/__404":
            self._send(404, BODY_404)
            return
        if path == "/api/__502":
            self._send(502, BODY_502)
            return

        echo = {
            "method": self.command,
            "path": path,
            "query": query,
            "raw_target": self.path,
            "body": body.decode("utf-8", errors="replace"),
            "content_type": self.headers.get("Content-Type"),
            "cookie": self.headers.get("Cookie"),
        }
        # Cambio 01 (F25, F27): con la cookie lang=es responde Content-Language: es, como haría
        # el backend real al traducir. Sirve para ver que nginx pasa los dos encabezados.
        language = {"Content-Language": "es"} if "lang=es" in (self.headers.get("Cookie") or "") else None
        if self.command == "POST" and path.endswith("/reviews"):
            self._send(202, json.dumps({"message_id": "stub-message-1", "echo": echo}))
            return
        self._send(200, json.dumps(echo), language)

    do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = do_HEAD = do_OPTIONS = _handle

    def log_message(self, format: str, *args) -> None:  # noqa: A002 (firma de la clase base)
        pass


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 8000), Handler).serve_forever()
