# llm-adapter (spec.md, plan.md §7). Mismo esquema que catalog-api.
FROM golang:1.24-alpine AS builder

WORKDIR /src

# Sin dependencias externas: no hay go.sum.
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
# Solo el servicio: el benchmark (cmd/bench) no entra en la imagen.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/llm-adapter ./cmd/llm-adapter

FROM alpine:3.21

COPY --from=builder /out/llm-adapter /usr/local/bin/llm-adapter

EXPOSE 8000

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/llm-adapter", "-healthcheck"]

ENTRYPOINT ["/usr/local/bin/llm-adapter"]
