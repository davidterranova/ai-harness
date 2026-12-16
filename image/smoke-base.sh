# The smoke test of the base target, read by `sh -es` in the image (image.yaml, `make smoke`): the
# engine, and each tool the board sync, onboarding and digest jobs call. The go target runs it too.
# A tool removed from the image fails here.
printf 'workflows:\n  default: feature\n  enabled: { feature: 4 }\n' > /tmp/project.yaml
harness validate --project /tmp/project.yaml
git --version
# git over HTTPS: needs the CA certificates and git's HTTPS transport.
git ls-remote --exit-code https://github.com/golangci/golangci-lint.git HEAD > /dev/null
# harness.yaml: base64 -w0, cp, mkdir and grep -E.
test "$(printf 'ai' | base64 -w0)" = "YWk="
printf 'a\n' | grep -qE '^(a|b)$'
mkdir -p /tmp/smoke/dir
cp /tmp/project.yaml /tmp/smoke/dir/project.yaml
test -s /tmp/smoke/dir/project.yaml
