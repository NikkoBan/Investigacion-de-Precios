# ============================================================
# PriceHawk — Dockerfile (multi-stage build, imagen mínima)
# Resultado: imagen Alpine ~15 MB, binario Go estático
# ============================================================

# ── Etapa 1: Build ──────────────────────────────────────────
FROM golang:1.22-alpine AS builder

# Dependencias para CGO (pgx no requiere CGO, pero colly puede)
RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /build

# Copiar go.mod primero para aprovechar el cache de capas Docker
COPY go.mod go.sum ./
RUN go mod download

# Copiar el código fuente
COPY . .

# Compilar ambos binarios: server y worker
# CGO_ENABLED=0 produce un binario estático sin dependencias de libc
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-w -s -X main.version=1.0.0" \
    -o /bin/pricehawk-server ./cmd/server

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-w -s" \
    -o /bin/pricehawk-worker ./cmd/worker

# ── Etapa 2: Imagen mínima ──────────────────────────────────
FROM alpine:3.19

# Certificados CA para HTTPS y timezone data
RUN apk add --no-cache ca-certificates tzdata

# Usuario no-root por seguridad
RUN adduser -D -u 1001 pricehawk
USER pricehawk

WORKDIR /app

# Copiar binarios desde la etapa de build
COPY --from=builder /bin/pricehawk-server /bin/pricehawk-worker ./

# Copiar migraciones (para ejecutarlas al inicio si es necesario)
COPY --from=builder /build/migrations ./migrations

EXPOSE 8080

# Por defecto corre el API server
# Para el worker: docker run ... ./pricehawk-worker
CMD ["./pricehawk-server"]

