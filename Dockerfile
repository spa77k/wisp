FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY server ./server
COPY games ./games
COPY modules ./modules
COPY cmd ./cmd
COPY launcher ./launcher
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/wisp ./cmd/wisp \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/rcon-cli ./cmd/rcon-cli \
 && mkdir -p /out/data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/wisp /usr/local/bin/wisp
COPY --from=build /out/rcon-cli /usr/local/bin/rcon-cli
COPY --from=build /out/data /data
WORKDIR /data
EXPOSE 25565 25575
ENTRYPOINT ["/usr/local/bin/wisp"]
