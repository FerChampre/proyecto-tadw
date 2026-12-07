#!/usr/bin/env bash
# Tests del contenedor (spec §14, nivel 3; plan §7): la imagen real del frontend contra
# un backend de prueba (stub_backend.py) que devuelve lo que recibe. Chequea N2–N7, N9,
# los encabezados de Q5, el log JSON de Q6 y el HEALTHCHECK de la imagen (spec §2).
#
#   npm run test:container                          # arma la imagen desde frontend/
#   FRONTEND_IMAGE=<tag> npm run test:container     # usa una imagen ya armada (sin build)
#   FRONTEND_TEST_PORT=18080 npm run test:container # puerto fijo (por defecto, uno libre)
#
# Necesita docker y curl (python3 es opcional: si no está, se usa el de la imagen del
# stub). Publica solo en 127.0.0.1 y no toca el compose: todo lo que crea lleva el
# prefijo dcicflix-fe-test- y se borra al terminar, pase lo que pase.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FRONTEND_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"
RUN_ID="$(date +%s)-$$"
PREFIX="dcicflix-fe-test-$RUN_ID"
NET="$PREFIX-net"
STUB="$PREFIX-stub"
FE="$PREFIX-frontend"
STUB_IMAGE="${STUB_IMAGE:-python:3.13-slim}"
MOVIE_ID="573a13a7f29313caabd1bee8"
BUILT_IMAGE=""
TMP="$(mktemp -d)"
FAILURES=0
PROBLEMS=()

cleanup() {
    local code=$?
    docker rm -f "$FE" "$STUB" >/dev/null 2>&1 || true
    docker network rm "$NET" >/dev/null 2>&1 || true
    if [[ -n "$BUILT_IMAGE" ]]; then
        docker rmi "$BUILT_IMAGE" >/dev/null 2>&1 || true
    fi
    rm -rf "$TMP"
    exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if command -v python3 >/dev/null 2>&1; then
    PY=(python3)
else
    PY=(docker run --rm -i "$STUB_IMAGE" python3)
fi

# --- Ayudas -----------------------------------------------------------------------

# req NOMBRE MÉTODO RUTA [args de curl...]: guarda $TMP/NOMBRE.{headers,body} y deja el
# status en STATUS (000 si curl falló).
req() {
    local name=$1 method=$2 path=$3
    shift 3
    rm -f "$TMP/$name.body" "$TMP/$name.headers"
    STATUS="$(curl -sS --max-time 20 -X "$method" -o "$TMP/$name.body" -D "$TMP/$name.headers" \
        -w '%{http_code}' "$@" "$BASE$path" 2>"$TMP/$name.curl")" || STATUS=000
}

# header NOMBRE ENCABEZADO: el valor del encabezado en la respuesta guardada ("" si no está).
header() {
    { grep -i "^$2:" "$TMP/$1.headers" 2>/dev/null || true; } | tail -n 1 | cut -d: -f2- |
        sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//'
}

body() { cat "$TMP/$1.body" 2>/dev/null || true; }

# expect DESCRIPCIÓN comando...: si el comando falla, anota el problema en el caso actual.
expect() {
    if ! "${@:2}"; then PROBLEMS+=("$1"); fi
}

eq() { [[ "$1" == "$2" ]]; }
contains() { [[ "$1" == *"$2"* ]]; }

# json_ok NOMBRE EXPRESIÓN: evalúa una expresión de Python sobre el cuerpo JSON (d).
json_ok() {
    "${PY[@]}" -c 'import json, sys; d = json.load(sys.stdin); sys.exit(0 if eval(sys.argv[1]) else 1)' \
        "$2" <"$TMP/$1.body" 2>/dev/null
}

# json_get NOMBRE EXPRESIÓN: imprime el valor de una expresión sobre el cuerpo JSON (d).
json_get() {
    "${PY[@]}" -c 'import json, sys; d = json.load(sys.stdin); sys.stdout.buffer.write(str(eval(sys.argv[1])).encode())' \
        "$2" <"$TMP/$1.body" 2>/dev/null || true
}

# report ID TÍTULO: imprime PASS o FAIL con los problemas anotados desde el último report.
report() {
    if ((${#PROBLEMS[@]} == 0)); then
        printf 'PASS  %-4s %s\n' "$1" "$2"
    else
        printf 'FAIL  %-4s %s\n' "$1" "$2"
        printf '        - %s\n' "${PROBLEMS[@]}"
        FAILURES=$((FAILURES + 1))
    fi
    PROBLEMS=()
}

# wait_status RUTA STATUS SEGUNDOS: espera a que RUTA responda STATUS.
wait_status() {
    local deadline=$((SECONDS + $3))
    while ((SECONDS < deadline)); do
        req wait GET "$1"
        if [[ "$STATUS" == "$2" ]]; then return 0; fi
        sleep 0.5
    done
    return 1
}

# El 503 que genera nginx cuando no alcanza al backend (F8).
expect_nginx_503() {
    expect "$1: status 503 (llegó $STATUS)" eq "$STATUS" 503
    expect "$1: Content-Type application/json (llegó '$(header "$1" Content-Type)')" \
        eq "$(header "$1" Content-Type)" application/json
    expect "$1: Retry-After 5 (llegó '$(header "$1" Retry-After)')" eq "$(header "$1" Retry-After)" 5
    expect "$1: cuerpo de 03 §4.1 con code dependency_unavailable (llegó '$(body "$1")')" json_ok "$1" \
        'd["error"]["code"] == "dependency_unavailable" and isinstance(d["error"]["message"], str) and d["error"]["details"] is None'
}

expect_health_ok() {
    expect "$1: status 200 (llegó $STATUS)" eq "$STATUS" 200
    expect "$1: Content-Type application/json (llegó '$(header "$1" Content-Type)')" \
        eq "$(header "$1" Content-Type)" application/json
    expect "$1: cuerpo {\"status\": \"ok\"} (llegó '$(body "$1")')" json_ok "$1" 'd == {"status": "ok"}'
}

# --- Imagen, red y contenedores -------------------------------------------------

if [[ -n "${FRONTEND_IMAGE:-}" ]]; then
    IMAGE="$FRONTEND_IMAGE"
    docker image inspect "$IMAGE" >/dev/null
    echo "Imagen: $IMAGE (sin build)"
else
    IMAGE="dcicflix-fe-test:$RUN_ID"
    BUILT_IMAGE="$IMAGE"
    echo "Armando la imagen desde $FRONTEND_DIR ..."
    docker build -t "$IMAGE" "$FRONTEND_DIR"
fi

docker network create "$NET" >/dev/null
# El backend todavía no existe: nginx tiene que arrancar igual (N2).
docker run -d --name "$FE" --network "$NET" -e BACKEND_URL=http://stub:8000 \
    -p "127.0.0.1:${FRONTEND_TEST_PORT:-}:8000" "$IMAGE" >/dev/null
PORT="$(docker port "$FE" 8000/tcp | head -n 1 | sed 's/.*://')"
BASE="http://127.0.0.1:$PORT"
echo "Frontend en $BASE (contenedor $FE)"

if ! wait_status /health 200 30; then
    echo "El frontend no respondió /health en 30 s. Logs:" >&2
    docker logs "$FE" >&2 || true
    exit 1
fi
echo

# --- Backend que todavía no arrancó ---------------------------------------------

req n2_never GET /api/movies
expect_nginx_503 n2_never
req n2_never_ext GET /api/movies/x.js
expect "n2_never_ext: /api/x.js también es JSON (llegó '$(header n2_never_ext Content-Type)')" \
    eq "$(header n2_never_ext Content-Type)" application/json
req n2_never_post POST "/api/movies/$MOVIE_ID/reviews" -H 'Content-Type: application/json' --data '{}'
expect_nginx_503 n2_never_post
req n9_never GET /health
expect_health_ok n9_never
report N2 "backend que todavía no arrancó: nginx arranca, /health 200 y /api/* da 503 dependency_unavailable con Retry-After: 5"

# --- Backend levantado ----------------------------------------------------------

docker create --name "$STUB" --network "$NET" --network-alias stub "$STUB_IMAGE" \
    python -u /stub_backend.py >/dev/null
docker cp "$SCRIPT_DIR/stub_backend.py" "$STUB:/stub_backend.py" >/dev/null
docker start "$STUB" >/dev/null
# nginx guarda la respuesta negativa del DNS hasta 10 s (resolver valid=10s).
if ! wait_status /api/__ping 200 40; then
    echo "El stub no respondió a través de nginx en 40 s (último status: $STATUS)." >&2
    docker logs "$FE" >&2 || true
    docker logs "$STUB" >&2 || true
    exit 1
fi

# N3: la ruta y la query llegan sin cambios, también con caracteres codificados.
for target in \
    "/api/movies?q=matrix&genre=Drama&page=2" \
    "/api/movies?q=am%C3%A9lie%20%26%20co&genre=Science%20Fiction&page=2&page_size=24" \
    "/api/movies/$MOVIE_ID/reviews?page=1&page_size=10"; do
    req n3 GET "$target"
    expect "$target: status 200 (llegó $STATUS)" eq "$STATUS" 200
    expect "$target: el backend recibió '$(body n3)'" json_ok n3 \
        "d['method'] == 'GET' and d['raw_target'] == '$target'"
done
report N3 "la ruta y la query llegan al backend sin cambios"

# N4: el cuerpo llega igual y el 202 vuelve sin cambios.
REVIEW_BODY='{"user_id":"usr_2000","rating":4,"comment":"Muy buena — ñandú, \"comillas\" y ✓"}'
printf '%s' "$REVIEW_BODY" >"$TMP/review.json"
req n4 POST "/api/movies/$MOVIE_ID/reviews" -H 'Content-Type: application/json' --data-binary "@$TMP/review.json"
expect "status 202 (llegó $STATUS)" eq "$STATUS" 202
expect "Content-Type application/json (llegó '$(header n4 Content-Type)')" eq "$(header n4 Content-Type)" application/json
expect "respuesta con message_id y el POST con su Content-Type (llegó '$(body n4)')" json_ok n4 \
    "d['message_id'] == 'stub-message-1' and d['echo']['method'] == 'POST' and d['echo']['path'] == '/api/movies/$MOVIE_ID/reviews' and d['echo']['content_type'] == 'application/json'"
expect "el backend recibió el mismo cuerpo (llegó '$(json_get n4 "d['echo']['body']")')" \
    eq "$(json_get n4 "d['echo']['body']")" "$REVIEW_BODY"
report N4 "POST con cuerpo JSON: el backend recibe el mismo cuerpo y su 202 llega sin cambios"

# N10 (cambio 01, F25 y F27): la cookie del idioma llega al backend y su Content-Language vuelve.
req n10 GET "/api/movies/$MOVIE_ID" -H 'Cookie: lang=es'
expect "status 200 (llegó $STATUS)" eq "$STATUS" 200
expect "el backend recibió la cookie lang=es (llegó '$(body n10)')" json_ok n10 "d['cookie'] == 'lang=es'"
expect "Content-Language es (llegó '$(header n10 Content-Language)')" eq "$(header n10 Content-Language)" es
report N10 "la cookie lang llega al backend y su Content-Language llega al navegador"

# N5: los errores del backend pasan sin cambios (status, cuerpo y Retry-After).
EXPECTED_503="$(docker exec -w / "$STUB" python -c 'import stub_backend; print(stub_backend.BODY_503, end="")')"
EXPECTED_404="$(docker exec -w / "$STUB" python -c 'import stub_backend; print(stub_backend.BODY_404, end="")')"
EXPECTED_502="$(docker exec -w / "$STUB" python -c 'import stub_backend; print(stub_backend.BODY_502, end="")')"
req n5_503 GET /api/__503
expect "503: status 503 (llegó $STATUS)" eq "$STATUS" 503
expect "503: Retry-After 5 (llegó '$(header n5_503 Retry-After)')" eq "$(header n5_503 Retry-After)" 5
expect "503: cuerpo del backend sin cambios (llegó '$(body n5_503)')" eq "$(body n5_503)" "$EXPECTED_503"
req n5_404 GET /api/__404
expect "404: status 404 (llegó $STATUS)" eq "$STATUS" 404
expect "404: cuerpo del backend sin cambios (llegó '$(body n5_404)')" eq "$(body n5_404)" "$EXPECTED_404"
# Un 502 del propio backend no es "backend inalcanzable": no se convierte en el 503 de nginx.
req n5_502 GET /api/__502
expect "502 del backend: status 502 (llegó $STATUS)" eq "$STATUS" 502
expect "502 del backend: cuerpo sin cambios (llegó '$(body n5_502)')" eq "$(body n5_502)" "$EXPECTED_502"
report N5 "los 503 (con Retry-After), 404 y 502 del backend llegan sin cambios"

# N6: fallback de la SPA.
req root GET /
expect "/: status 200 (llegó $STATUS)" eq "$STATUS" 200
for route in "/movies/$MOVIE_ID" /audit; do
    name="n6_${route//[^a-z0-9]/_}"
    req "$name" GET "$route"
    expect "$route: status 200 (llegó $STATUS)" eq "$STATUS" 200
    expect "$route: Content-Type text/html (llegó '$(header "$name" Content-Type)')" \
        eq "$(header "$name" Content-Type | cut -d';' -f1)" text/html
    expect "$route: el cuerpo es index.html" cmp -s "$TMP/$name.body" "$TMP/root.body"
    expect "$route: Cache-Control no-cache (llegó '$(header "$name" Cache-Control)')" \
        eq "$(header "$name" Cache-Control)" no-cache
done
report N6 "/movies/{id} y /audit responden index.html con 200"

# N7: un archivo real de /assets/ referenciado por index.html.
ASSET="$({ grep -oE '/assets/[^"]+\.js' "$TMP/root.body" || true; } | head -n 1)"
if [[ -z "$ASSET" ]]; then
    PROBLEMS+=("index.html no referencia ningún /assets/*.js")
else
    req asset GET "$ASSET"
    expect "$ASSET: status 200 (llegó $STATUS)" eq "$STATUS" 200
    expect "$ASSET: Cache-Control immutable de un año (llegó '$(header asset Cache-Control)')" \
        eq "$(header asset Cache-Control)" "public, max-age=31536000, immutable"
    expect "$ASSET: Content-Type JavaScript (llegó '$(header asset Content-Type)')" \
        contains "$(header asset Content-Type)" javascript
fi
req asset_missing GET /assets/no-existe-0000.js
expect "/assets/ inexistente: 404 y no index.html (llegó $STATUS)" eq "$STATUS" 404
report N7 "${ASSET:-/assets/*.js}: 200 con caché immutable de un año"

# Q5: encabezados de seguridad en todo lo que sirve nginx, también en los errores.
req api_ok GET /api/movies
for name in root n6__audit asset api_ok n5_404 n2_never; do
    [[ -f "$TMP/$name.headers" ]] || continue
    what="$name ($(head -n 1 "$TMP/$name.headers" | tr -d '\r'))"
    expect "$what: Server sin versión (llegó '$(header "$name" Server)')" eq "$(header "$name" Server)" nginx
    expect "$what: X-Content-Type-Options nosniff" eq "$(header "$name" X-Content-Type-Options)" nosniff
    expect "$what: Referrer-Policy no-referrer" eq "$(header "$name" Referrer-Policy)" no-referrer
    csp="$(header "$name" Content-Security-Policy)"
    expect "$what: CSP con scripts, estilos y conexiones al mismo origen e imágenes de self, data: y https: (llegó '$csp')" \
        "${PY[@]}" -c '
import sys
csp = {p.split()[0]: set(p.split()[1:]) for p in sys.argv[1].split(";") if p.strip()}
ok = (csp.get("default-src") == {"'"'self'"'"}
      and csp.get("script-src") == {"'"'self'"'"}
      and csp.get("connect-src") == {"'"'self'"'"}
      and "'"'self'"'" in csp.get("style-src", set())
      and csp.get("img-src") == {"'"'self'"'", "data:", "https:"})
sys.exit(0 if ok else 1)' "$csp"
done
report Q5 "nginx sin versión, nosniff, no-referrer y CSP en /, rutas de la SPA, /assets, /api y errores"

# --- Backend caído --------------------------------------------------------------

docker stop -t 1 "$STUB" >/dev/null
req n2_down GET /api/movies
expect_nginx_503 n2_down
req n9_down GET /health
expect_health_ok n9_down
report N2 "backend caído: /api/* da 503 dependency_unavailable con Retry-After: 5"
report N9 "/health responde 200 {\"status\": \"ok\"} con el backend caído"

# --- Logs (Q6) ------------------------------------------------------------------

docker logs "$FE" 2>/dev/null >"$TMP/stdout.log"
log_problems="$("${PY[@]}" -c '
import json, sys
from datetime import datetime
problems, entries = [], []
for n, line in enumerate(sys.stdin.read().splitlines(), 1):
    if not line.strip():
        continue
    try:
        e = json.loads(line)
        assert isinstance(e, dict)
    except Exception:
        problems.append(f"línea {n} no es JSON: {line[:120]}")
        continue
    entries.append(e)
    missing = {"ts", "level", "service", "msg", "method", "path", "status", "duration_s"} - e.keys()
    if missing:
        problems.append(f"línea {n} sin {sorted(missing)}: {line[:120]}")
        continue
    try:
        datetime.fromisoformat(e["ts"])
    except Exception:
        problems.append(f"línea {n}: ts no es ISO-8601: {e['ts']}")
    expected = "error" if e["status"] >= 500 else "warn" if e["status"] >= 400 else "info"
    if (e["service"], e["msg"], e["level"]) != ("frontend", "request", expected):
        problems.append(f"línea {n}: service/msg/level incorrectos: {line[:160]}")
    if not isinstance(e["status"], int) or not isinstance(e["duration_s"], (int, float)):
        problems.append(f"línea {n}: status o duration_s no son números: {line[:160]}")
if not entries:
    problems.append("no hay ninguna línea de log")
if any(e.get("path") == "/health" for e in entries):
    problems.append("/health aparece en el log")
if not any(e.get("path") == sys.argv[1] and e.get("status") == 200 for e in entries):
    problems.append(f"falta la línea de {sys.argv[1]} con su ruta original y status 200")
if not any(e.get("path") == "/api/movies" and e.get("status") == 503 and e.get("level") == "error" for e in entries):
    problems.append("falta la línea del 503 de /api/movies con level error")
if not any(e.get("status") == 404 and e.get("level") == "warn" for e in entries):
    problems.append("falta una línea de 404 con level warn")
print("\n".join(problems))' "/movies/$MOVIE_ID" <"$TMP/stdout.log" 2>&1)" || log_problems="no se pudo analizar el log: $log_problems"
while IFS= read -r line; do
    if [[ -n "$line" ]]; then PROBLEMS+=("$line"); fi
done <<<"$log_problems"
report Q6 "stdout: una línea JSON por pedido con ts, level, service, msg, method, path, status y duration_s; /health no se loguea"

# --- HEALTHCHECK de la imagen (spec §2) ------------------------------------------

health=""
deadline=$((SECONDS + 40))
while ((SECONDS < deadline)); do
    health="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}sin HEALTHCHECK{{end}}' "$FE")"
    [[ "$health" == "starting" ]] || break
    sleep 1
done
expect "estado del healthcheck: healthy (llegó '$health')" eq "$health" healthy
report HC "el HEALTHCHECK de la imagen (wget a 127.0.0.1:8000/health) deja el contenedor healthy"

echo
if ((FAILURES > 0)); then
    echo "Fallaron $FAILURES casos. Últimas líneas del log de errores de nginx (stderr):"
    docker logs "$FE" 2>&1 >/dev/null | tail -n 20 || true
    exit 1
fi
echo "Todos los casos pasaron."
