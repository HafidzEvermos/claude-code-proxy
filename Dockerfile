FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o ccproxy ./cmd/server

FROM alpine:3.20
WORKDIR /app
COPY --from=builder /app/ccproxy .
EXPOSE 8080 8081
CMD ["./ccproxy"]
