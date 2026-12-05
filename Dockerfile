# ETAP 1: Budowanie frontendu (opcjonalnie, jeśli masz Reacta)
FROM node:20-alpine AS ui-builder
WORKDIR /app/ui
COPY ui/package*.json ./
RUN npm install
COPY ui/ ./
RUN npm run build

# ETAP 2: Budowanie backendu Go
FROM golang:1.22-alpine AS backend-builder
# Instalujemy git i certyfikaty (potrzebne do pobierania modułów z GitHub)
RUN apk add --no-cache git ca-certificates

WORKDIR /app

# Kopiujemy pliki modułów i pobieramy zależności (cache-friendly)
COPY go.mod go.sum ./
RUN go mod download

# Kopiujemy resztę kodu i budujemy binarkę
COPY . .
# CGO_ENABLED=0 tworzy statyczną binarkę, która zadziała na "chudych" obrazach
RUN CGO_ENABLED=0 GOOS=linux go build -o /server ./cmd/server/main.go

# ETAP 3: Obraz końcowy (Production)
FROM alpine:latest
RUN apk add --no-cache ca-certificates tzdata

# Tworzymy nieuprzywilejowanego użytkownika (bezpieczeństwo!)
RUN adduser -D -u 10001 appuser
USER appuser

WORKDIR /home/appuser/

# Kopiujemy binarkę z etapu backend-builder
COPY --from=backend-builder /server ./server

# Kopiujemy zbudowane UI (jeśli używasz Reacta) lub szablony HTML
# COPY --from=ui-builder /app/ui/dist ./ui/dist
# COPY --from=backend-builder /app/migrations ./migrations

# Porty: 8080 (HTTP/Metrics), 50051 (gRPC)
EXPOSE 8080 50051

# Uruchomienie aplikacji
ENTRYPOINT ["./server"]