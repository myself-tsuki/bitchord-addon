# Muzo Data addon for BitChord: static Go binary on a distroless image.
#   docker build -t muzo-bitchord-addon .
#   docker run -d -p 8787:8787 muzo-bitchord-addon
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/addon ./cmd/addon

FROM gcr.io/distroless/static-debian12:nonroot
ENV PORT=8787
COPY --from=build /out/addon /addon
USER nonroot:nonroot
EXPOSE 8787
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 CMD ["/addon", "-healthcheck"]
ENTRYPOINT ["/addon"]
