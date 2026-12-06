FROM golang:1.25-alpine AS builder
ENV GOTOOLCHAIN=local
WORKDIR /src/auth

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/auth ./cmd

FROM alpine:3.23 AS runner
WORKDIR /app
COPY --from=builder /out/auth ./auth
USER 65532:65532
ENTRYPOINT ["./auth"]
