# The multiplayer relay server. Build from the repository root:
#
#	docker build -f cmd/lobby/Dockerfile --build-arg VERSION=v1.2.3 .
#
# The server is cross-compiled on the build platform, so multi-platform
# builds need no emulation.

FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/lobby cmd/lobby
COPY internal internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
	-ldflags "-s -w -X github.com/Yeti47/open-nations/internal/version.Version=$VERSION" \
	-o /out/open-nations-lobby ./cmd/lobby
RUN mkdir -p /out/data/saves

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/open-nations-lobby /open-nations-lobby
# Saved network games with -saves /data/saves; a named volume on /data
# keeps them across container upgrades (owned by nonroot).
COPY --from=build --chown=65532:65532 /out/data /data
VOLUME /data
EXPOSE 7480
USER nonroot:nonroot
ENTRYPOINT ["/open-nations-lobby"]
