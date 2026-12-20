# The smoke test of the go target, run after smoke-base.sh in the same shell (image.yaml,
# `make smoke`): the tools of an agent run and of the `checks` of .ai-harness/project.yaml. A tool
# removed from the image fails here.
claude --version
go version
golangci-lint --version
make --version
# The engine's sandbox. Only its presence: the smoke test's container is not run with the options of
# internal/sandbox/container-options, so bwrap cannot create its namespaces here.
bwrap --version
tar --version > /dev/null
printf 'x' | sha256sum > /dev/null
# The Go toolchain builds, vets, formats and tests a module, as the checks do.
mkdir -p /tmp/smoke/mod
cd /tmp/smoke/mod
printf 'module smoke\n\ngo 1.21\n' > go.mod
printf 'package smoke\n\nfunc Add(a, b int) int { return a + b }\n' > smoke.go
printf 'package smoke\n\nimport "testing"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal("add")\n\t}\n}\n' > smoke_test.go
test -z "$(gofmt -l .)"
go vet ./...
go test ./...
