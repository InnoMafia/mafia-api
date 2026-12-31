BUF ?= buf

.PHONY: check generate

generate:
	$(BUF) generate

check:
	@grep -rnEi '·|•|‧|∙|⋅|・|●|◦|⦁|[[:blank:]]\.[[:blank:]]|&(middot|bull|bullet|centerdot|sdot|#0*(183|8226|8231|8729|8901)|#x0*(b7|2022|2027|2219|22c5));|\\(u|x)?0*(b7|2022|2027|2219|22c5)\b' internal && { echo 'Remove dot separators from UI labels'; exit 1; } || test $$? -eq 1
	$(BUF) lint
	$(BUF) format --diff --exit-code
	test -z "$$(gofmt -l openapi.go cmd internal gen)"
	go vet ./...
	go test -race ./...
	go build ./...
