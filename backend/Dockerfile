# PROVISORIO: reemplazar por la implementación real de backend.
#
# Gateway/BFF: única entrada del frontend, publica review.submitted y expone /api (05 §1).
# Mientras tanto cumple el contrato mínimo de todo servicio HTTP (03-convenciones.md §4):
# escucha en el puerto 8000 y responde GET /health con 200 {"status": "ok"}.
# Cualquier otra ruta responde 404.
FROM busybox:1.37
RUN mkdir -p /www && printf '{"status": "ok"}' > /www/health
CMD ["httpd", "-f", "-v", "-p", "8000", "-h", "/www"]
