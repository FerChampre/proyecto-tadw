# `chatbot` â€” Cambio 01: Cascada de timeouts, `features.chat`, accesibilidad del drawer y ajustes de `recommender`

**Estado:** implementado entre `7478b89` (PR #16), `a2e211c` (PR #18), `fb4dcb6` (PR #21) y `2ccf018` (PR #22).  
**CÃ³mo se lee.** Este documento describe **Ãºnicamente lo que cambia o se agrega** respecto de la especificaciÃ³n base ([spec.md](../../spec.md)). Todo lo demÃ¡s (`pipeline` RAG, verificador anti-alucinaciÃ³n, `POST /v1/chat`, aislamiento en `app_net`) sigue vigente tal como en la base.

---

## 1. Requisitos modificados o aÃ±adidos

### Requirement: Cascada de timeouts Nginx â†’ `backend` â†’ `chatbot` â†’ `llm-adapter`
En `docker-compose.yml` y `frontend/nginx/default.conf.template`, la cadena de timeouts para el flujo conversacional SHALL respetar el orden estricto `nginx > backend > chatbot`:
- `frontend/nginx/default.conf.template`: `proxy_read_timeout` pasa de `30s` a `70s` (evita cortes `504` en HTML mientras el `backend` espera respuesta o devuelve JSON controlado).
- `backend`: `CHATBOT_TIMEOUT_S` pasa de `"25"` a `"45"` en `docker-compose.yml` (manteniendo el default en cÃ³digo en `25s`).
- `chatbot`: `LLM_ADAPTER_TIMEOUT_S` pasa de `"22"` a `"35"` en `docker-compose.yml` (manteniendo el default en cÃ³digo en `22s`).

#### Scenario: Timeout en fallback local sin 504 de Nginx
- **WHEN** `chatbot` demora hasta `35s` llamando a `llm-adapter` en fallback CPU
- **THEN** `backend` (`45s`) y `nginx` (`70s`) aguardan lo suficiente para entregar `200 OK` o traducir el corte a `503 dependency_unavailable` en JSON (nunca `504` de Nginx)

### Requirement: ExposiciÃ³n y uso explÃ­cito de `features.chat` en `/api/status`
El endpoint `GET /api/status` de `backend` SHALL exponer `{"state": "...", "features": {"vote": bool, "recommendations": bool, "chat": bool}}`, siendo `features.chat` `true` Ãºnicamente cuando `state == "indexed"`. En `frontend`, `ChatDrawer` MUST leer `features.chat` (en lugar de `features.recommendations`) para habilitar o bloquear el compositor y el envÃ­o hacia `POST /api/chat`.

#### Scenario: HabilitaciÃ³n desacoplada mediante `features.chat`
- **WHEN** `GET /api/status` responde `features.chat: false` (antes de `indexed`) o `features.chat: true` (`indexed`)
- **THEN** `ChatDrawer` habilita o bloquea el ingreso de mensajes exactamente en funciÃ³n de `features.chat`

### Requirement: Accesibilidad, voseo, turno Ãºnico tras error y smoke test en `frontend`
- **Accesibilidad en `ChatDrawer`:** `<aside id="chat-drawer" role="dialog">` MUST declarar `aria-modal="true"`, atrapar el foco con `Tab` / `Shift+Tab` dentro de los elementos enfocables visibles del panel, enfocar al abrir el textarea (o el primer elemento enfocable disponible si estÃ¡ deshabilitado) y restaurar el foco al elemento disparador al cerrar.
- **Turno tras error (`FailedTurn.turnId`):** si una consulta falla y el usuario escribe y envÃ­a un **nuevo** mensaje en lugar de pulsar *Reintentar*, `ChatDrawer` MUST reemplazar el turno fallido huÃ©rfano en la conversaciÃ³n y en el historial enviado, evitando dos turnos `role: "user"` consecutivos. Pulsar *Reintentar* MUST reutilizar el turno fallido existente.
- **Voseo y limpieza:** las sugerencias iniciales en espaÃ±ol MUST mantener voseo rioplatense uniforme (`"Recomendame..."`); se eliminan `openChat` (cÃ³digo muerto en `headerContext.tsx`) y comentarios obsoletos `"(OpciÃ³n A)"`.
- **Cobertura de sistema (`frontend/tests/system/chat.test.ts`):** debe existir un smoke test end-to-end contra `POST /api/chat` verificando validaciones `400 invalid_request` (mensaje vacÃ­o / `user_id` inexistente), `503 not_ready` antes de `indexed` y `200 OK` acorde a `chatResponseShape` cuando `features.chat` / `recommendations` estÃ¡ activo.

#### Scenario: Focus trap, restauraciÃ³n de foco y reemplazo de turno tras error
- **WHEN** el usuario abre `ChatDrawer`, presiona `Tab`/`Shift+Tab`, recibe un `503`, escribe una nueva consulta en vez de reintentar y luego cierra con `Escape`
- **THEN** el foco cicla dentro del diÃ¡logo, el nuevo `POST /api/chat` no incluye el turno fallido en UI ni en `history`, y al cerrar el foco vuelve al botÃ³n `Asistente`

### Requirement: FlexibilizaciÃ³n de `GET /v1/search` y `SearchIndex` CSC en `recommender`
En `recommender/app/api/routes.py` y `app/engine/content_model.py`:
- `GET /v1/search` SHALL aceptar `q` vacÃ­o por defecto (`default=""`) siempre que se informe al menos uno de `{q, genre, year_from, year_to}` (permitiendo asÃ­ la relajaciÃ³n `q=""` + filtros que ejecuta `chatbot` en Paso 2), con `limit` por defecto `8` (`1..50`) y rango de aÃ±os `1870..2100`.
- `SearchIndex` MUST usar almacenamiento columnar **CSC** en `float32` L2-normalizado (y filtrar *stopwords* inglesas en consultas multi-palabra preservando tÃ­tulos compuestos exclusivamente de *stopwords*, p. ej. `"Up"` o `"It"`).
- El runtime de `recommender` queda unificado con `sanitizer` en **Python 3.13 + `uv 0.13`** (`pyproject.toml`, `uv.lock`, `.python-version`).

#### Scenario: BÃºsqueda relajada sin `q` usando filtros estructurados
- **WHEN** `chatbot` relaja una consulta sin resultados hacia `recommender GET /v1/search?genre=Sci-Fi&year_from=1990&year_to=1999&limit=8`
- **THEN** `recommender` responde `200 OK` con hasta 8 pelÃ­culas de ese gÃ©nero y dÃ©cada ordenadas por IMDb WR sin devolver `400`

### Requirement: EjecuciÃ³n no-root en `chatbot/Dockerfile`
`chatbot/Dockerfile` MUST crear un usuario sin privilegios (`appuser`, UID `10001`) y ejecutar el binario bajo `USER appuser`.
