trivy() {
  docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
    -v cache:/root/.cache -e TRIVY_QUIET=1 --platform=linux/amd64 "$image" image "$@"
}
docker create --name c -p 8080:8080 "$img"
fail "$img" "docker create failed: $c"
echo "run docker pull alpine:3.20 to update"
