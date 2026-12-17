FROM golang:1.25-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/waterlevel .
RUN mkdir -p /data && chown 65532:65532 /data

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /data

COPY --from=build /out/waterlevel /usr/local/bin/waterlevel
COPY --from=build --chown=65532:65532 /data /data

ENV LISTEN_ADDR=:8080
ENV DATABASE_PATH=/data/waterlevel.db
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/waterlevel"]
