FROM golang:1.24-alpine AS builder
WORKDIR /src

COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/chatbot ./cmd/chatbot

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 appuser
USER appuser

COPY --from=builder /out/chatbot /chatbot
EXPOSE 8000

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD ["/chatbot", "-healthcheck"]

ENTRYPOINT ["/chatbot"]
