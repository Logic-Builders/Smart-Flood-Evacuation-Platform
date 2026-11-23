# Multi-stage: build Go API binary
FROM golang:1.25-alpine AS builder

WORKDIR /src
RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /api ./cmd/api

# Runtime image
FROM alpine:3.21

RUN apk add --no-cache ca-certificates wget \
    && addgroup -S app && adduser -S app -G app
WORKDIR /app

COPY --from=builder /api /app/api

ENV PORT=8080
EXPOSE 8080
USER app

CMD ["/app/api"]
