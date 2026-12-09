.PHONY: web test run
web:
	cd web && hugo --minify
test:
	go vet ./... && go test -race ./...
run: web
	go run ./cmd/server
