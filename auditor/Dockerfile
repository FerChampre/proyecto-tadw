# PROVISORIO: reemplazar por la implementación real de auditor.
#
# Consume curation.change_applied, guarda audit_records y expone /v1/summary y /v1/records (04 §5.3, 05 §4).
# Mientras tanto cumple el contrato mínimo de todo servicio HTTP (03-convenciones.md §4):
# escucha en el puerto 8000 y responde GET /health con 200 {"status": "ok"}.
# Cualquier otra ruta responde 404.
FROM busybox:1.37
RUN mkdir -p /www && printf '{"status": "ok"}' > /www/health
CMD ["httpd", "-f", "-v", "-p", "8000", "-h", "/www"]
