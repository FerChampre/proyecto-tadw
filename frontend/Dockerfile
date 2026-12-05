# PROVISORIO: reemplazar por la implementación real del frontend.
#
# Cumple el contrato mínimo (03-convenciones.md §4):
# - escucha en el puerto 8000 (el compose lo publica como 8080 en el host);
# - GET /health responde 200 {"status": "ok"};
# - reenvía /api/* al backend (BACKEND_URL) sin reescribir la ruta;
# - sirve una página de marcador de posición para todo lo demás.
FROM nginx:1.27-alpine
# La imagen oficial reemplaza las variables (${BACKEND_URL}) de los templates al arrancar.
COPY default.conf.template /etc/nginx/templates/default.conf.template
COPY index.html /usr/share/nginx/html/index.html
