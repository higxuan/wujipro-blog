FROM golang:1.22-alpine AS builder

WORKDIR /app
COPY api/go.mod api/go.sum ./
RUN go mod download
COPY api/main.go .
RUN CGO_ENABLED=0 go build -o /blog-api main.go

FROM alpine:3.19

RUN apk add --no-cache git ca-certificates
COPY --from=builder /blog-api /usr/local/bin/blog-api

EXPOSE 8080
ENTRYPOINT ["blog-api"]
