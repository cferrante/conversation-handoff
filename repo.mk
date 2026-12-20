# This repo's own checks, added to verify-fast (see the Makefile). The Go checks need the Go
# that mise.toml pins (make setup installs it) and, for go-test, a running Postgres reached
# through TEST_DATABASE_URL (default: the local Unix socket, database postgres).
.PHONY: go-fmt go-vet go-test
REPO_CHECKS += go-fmt go-vet go-test

# gofmt -l lists files whose formatting differs; any listed file fails the check.
go-fmt:
	@out=$$(gofmt -l .); [ -z "$$out" ] || { echo "go-fmt: run gofmt -w on:" >&2; echo "$$out" >&2; exit 1; }

go-vet:
	@go vet ./...

# -race finds data races in the concurrent code; -count=1 never reuses a cached result,
# since the tests depend on the database as well as the code.
go-test:
	@go test -race -count=1 ./...

# make run: start everything and play the sample conversation (scripts/run says how).
.PHONY: run
run:
	@scripts/run

# make waiting: list the conversations that wait for a person, and why. It reads the database
# make run uses, or the one DATABASE_URL names.
.PHONY: waiting
waiting:
	@go run ./cmd/waiting

# make eval: measure how often the model that MODEL_URL and MODEL_NAME choose answers as it
# should, and write docs/evaluation.md. It needs a real model, so no check runs it.
.PHONY: eval
eval:
	@go run ./cmd/eval
