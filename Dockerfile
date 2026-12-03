# syntax=docker/dockerfile:1.7
FROM golang:1.24-bookworm AS build
ARG VERSION=dev
ARG COMMIT=none
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOTOOLCHAIN=auto GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -tags timetzdata \
  -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
  -o /out/indexer ./cmd/indexer && \
  CGO_ENABLED=0 GOOS=linux go build -trimpath -tags timetzdata \
  -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
  -o /out/apiserver ./cmd/apiserver && \
  CGO_ENABLED=0 GOOS=linux go build -trimpath -tags timetzdata \
  -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
  -o /out/reconciler ./cmd/reconciler && \
  CGO_ENABLED=0 GOOS=linux go build -trimpath -tags timetzdata \
  -ldflags "-s -w" -o /out/sampler ./cmd/sampler && \
  printf 'nonroot:x:10001:10001::/:/sbin/nologin\n' > /out/passwd && \
  printf 'nonroot:x:10001:\n' > /out/group

FROM scratch AS runtime
WORKDIR /app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/passwd /etc/passwd
COPY --from=build /out/group /etc/group
COPY --from=build /out/indexer /app/indexer
COPY --from=build /out/apiserver /app/apiserver
COPY --from=build /out/reconciler /app/reconciler
COPY --from=build /out/sampler /app/sampler
USER 10001:10001
EXPOSE 8080 8081
ENTRYPOINT ["/app/indexer"]
