# syntax=docker/dockerfile:1.7

# ---- build ----
FROM golang:1.26-alpine AS build
WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=unknown

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/api ./cmd/api && \
    CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/webhooks ./cmd/webhooks && \
    CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/worker ./cmd/worker && \
    CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/migrate ./cmd/migrate && \
    CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/seed ./scripts/seed
# Brexit defaults to Postgres+River for workflows. The Temporal
# adapter is a documented stub at internal/adapters/workflows/temporal/doc.go;
# if/when it ships, re-add a cmd/temporal-worker build step here.

# ---- runtime ----
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app

COPY --from=build /out/api              /usr/local/bin/api
COPY --from=build /out/webhooks         /usr/local/bin/webhooks
COPY --from=build /out/worker           /usr/local/bin/worker
COPY --from=build /out/migrate          /usr/local/bin/migrate
COPY --from=build /out/seed             /usr/local/bin/seed
