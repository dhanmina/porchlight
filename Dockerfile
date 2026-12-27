FROM golang:1.25-alpine AS build
RUN apk add --no-cache gcc musl-dev git
WORKDIR /src
ARG VERSION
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
