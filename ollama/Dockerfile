# Servidor del modelo local del llm-adapter (docs/sdd/llm-adapter/spec.md §2, plan §4.7).
#
# El modelo se descarga durante el build y queda dentro de la imagen: al correr no
# hace falta internet (la red llm_net es interna) ni ningún paso manual. Sin volumen:
# un volumen guardaría un modelo viejo si después se cambia LLM_MODEL.
FROM ollama/ollama:0.40.21

# Lo pasa el compose, desde la misma ancla que el LLM_MODEL del llm-adapter.
# Hasta 3 intentos: una falla pasajera de la red cortaría todo el build.
ARG LLM_MODEL
RUN test -n "$LLM_MODEL" || { echo "falta el build arg LLM_MODEL" >&2; exit 1; }; \
    ollama serve >/dev/null 2>&1 & \
    for i in $(seq 1 30); do ollama list >/dev/null 2>&1 && break; sleep 1; done; \
    for attempt in 1 2 3; do \
      ollama pull "$LLM_MODEL" && exit 0; \
      echo "falló la descarga de $LLM_MODEL (intento $attempt de 3)" >&2; sleep 5; \
    done; \
    exit 1

# El modelo queda cargado entre lotes; hay un solo modelo; contexto por slot (plan §4.1).
# OLLAMA_NUM_PARALLEL lo pone el compose, con la misma ancla que LLM_MAX_CONCURRENCY.
#
# LLAMA_ARG_CACHE_RAM=0: Ollama corre el modelo con llama-server, que por defecto guarda
# en RAM la caché de cada prompt procesado, hasta 8 GB. Con reseñas que no se repiten
# no sirve, y la memoria crecía ~0,85 MiB por reseña (2,5 GB al terminar la curación;
# docs/sdd/llm-adapter/BENCHMARK.md §4). Ollama no le pasa --cache-ram, así que toma esta variable.
ENV OLLAMA_KEEP_ALIVE=-1 \
    OLLAMA_MAX_LOADED_MODELS=1 \
    OLLAMA_CONTEXT_LENGTH=2048 \
    LLAMA_ARG_CACHE_RAM=0

HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 \
  CMD ["ollama", "list"]
