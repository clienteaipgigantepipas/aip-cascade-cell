# Servico "captura" (Railway): cmd/api + cmd/worker no mesmo container, como no AIP-CASCADE.
# Contexto de build: raiz do repositorio (contracts/categorias.json e migrations/ vao embutidos no binario).

# ---- build ----
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY contracts ./contracts
COPY migrations ./migrations
COPY internal ./internal
COPY cmd ./cmd
RUN mkdir -p /out \
 && for c in api worker migrate mint-token; do \
      CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-w -s" -o /out/$c ./cmd/$c || exit 1; \
    done

# ---- runtime ----
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 10001 app
WORKDIR /app
COPY --from=build /out/ /app/
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN sed -i 's/\r$//' /app/docker-entrypoint.sh && chmod 0555 /app/docker-entrypoint.sh /app/api /app/worker /app/migrate /app/mint-token
# Railway injeta PORT; a API escuta em todas as interfaces dentro do container
ENV API_HOST=0.0.0.0 \
    PORT=8080 \
    SPREADSHEET_MODE=google \
    TZ=America/Sao_Paulo
USER 10001
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/health" || exit 1
ENTRYPOINT ["/app/docker-entrypoint.sh"]
