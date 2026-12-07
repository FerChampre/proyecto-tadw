# Frontend de DCIC-Flix26 (plan §6): compila la SPA con Node y la sirve con nginx.
# La imagen final no tiene Node.

FROM node:24-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# tsc -b && vite build → dist/. Los tests no corren acá: si fallaran,
# docker compose up --build no levantaría.
RUN npm run build

FROM nginx:1.27-alpine
# BACKEND_URL es un valor de respaldo (el compose lo define igual): sin él la plantilla
# quedaría con ${BACKEND_URL} literal y nginx no arrancaría. Se lee al arrancar, no al
# compilar. NGINX_ENTRYPOINT_QUIET_LOGS apaga los mensajes de texto del entrypoint,
# para que stdout quede solo con el log JSON (spec Q6).
ENV BACKEND_URL=http://backend:8000 \
    NGINX_ENTRYPOINT_QUIET_LOGS=1
# El entrypoint de la imagen oficial pasa /etc/nginx/templates/*.template por envsubst
# y deja el resultado en /etc/nginx/conf.d/ (reemplaza el default.conf de la imagen).
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY nginx/security-headers.conf /etc/nginx/snippets/security-headers.conf
# Se borran index.html y 50x.html de la imagen: solo se sirve lo que genera vite build.
RUN rm -rf /usr/share/nginx/html/*
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8000
# 127.0.0.1 y no localhost: localhost puede resolver a ::1 y nginx escucha solo en IPv4.
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8000/health || exit 1
