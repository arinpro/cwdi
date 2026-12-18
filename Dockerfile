# Release image, built by GoReleaser (dockers_v2) from binaries it already
# compiled; the build context holds linux/amd64/server and linux/arm64/server.
# For a local image built from source, see deploy/Dockerfile.local.
# Distroless static: no shell, no package manager, runs as non-root.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/server /server
COPY THIRD_PARTY_NOTICES /THIRD_PARTY_NOTICES
# distroless nonroot, as a number so Kubernetes can verify runAsNonRoot.
# (Dockerfiles have no end-of-line comments.)
USER 65532:65532
EXPOSE 8080 9464
ENTRYPOINT ["/server"]
