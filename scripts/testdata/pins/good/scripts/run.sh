image=$(tool_image trivy)
docker run --rm "$image" --version
