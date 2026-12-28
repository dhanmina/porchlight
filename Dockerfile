# Always the newest Go, because only that one gets all fixes for security holes.
FROM golang:1-alpine AS build
RUN apk add --no-cache gcc musl-dev git
WORKDIR /src
ARG VERSION
# SQLite takes most of the time, and it almost never changes. So it gets its own step, which
# the next build can use again. The flags are the same as in build.sh.
COPY go.mod go.sum ./
RUN go mod download && CGO_ENABLED=1 go build -trimpath -tags 'netgo osusergo sqlite_omit_load_extension' github.com/mattn/go-sqlite3
COPY . .
RUN ./build.sh && mkdir /data

FROM scratch
COPY --from=build /src/porchlight /porchlight
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /data /data
ENV PORCHLIGHT_DATA=/data
EXPOSE 8060
VOLUME /data
HEALTHCHECK --interval=1m --timeout=6s --start-period=30s CMD ["/porchlight", "health"]
ENTRYPOINT ["/porchlight"]
