# Revpay Connect API: a static Go binary on a small Alpine base.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/revpay ./cmd/server

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata wget && adduser -D -u 10001 revpay
ENV TZ=Africa/Nairobi ADDR=:8000
COPY --from=build /out/revpay /usr/local/bin/revpay
USER revpay
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD wget -qO- http://127.0.0.1:8000/health || exit 1
ENTRYPOINT ["revpay"]
