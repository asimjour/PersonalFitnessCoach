# Multi-stage build for the Spotter 24/7 API server (docs/spec/09-infra.md §9.3).
FROM golang:1.26 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/spotter-api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/spotter-api /spotter-api

EXPOSE 8080
ENTRYPOINT ["/spotter-api"]
