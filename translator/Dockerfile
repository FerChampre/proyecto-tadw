FROM golang:1.24-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/translator ./cmd/translator

FROM alpine:3.21

RUN apk add --no-cache ca-certificates \
  && adduser -D -u 10001 appuser \
  && mkdir -p /data/cache \
  && chown -R appuser:appuser /data/cache

COPY --from=builder /out/translator /usr/local/bin/translator

USER appuser

EXPOSE 8000

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/translator", "-healthcheck"]

ENTRYPOINT ["/usr/local/bin/translator"]
