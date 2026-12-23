.PHONY: verify fmt vet test race api audit shutdown

verify: fmt vet test race api audit

fmt:
	@files=$$(gofmt -l cmd internal docs); \
	if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

# Newman protects the HTTP contract when installed; otherwise the Go contract
# suite exercises the same routes, statuses and authorisation cells.
api:
	@if command -v newman >/dev/null 2>&1; then \
		newman run postman/addis-eats.json -e postman/local.json; \
	else \
		echo "newman not installed; running Go contract suite instead"; \
		go test ./cmd/api -run TestContract -count=1; \
	fi

audit:
	./scripts/audit.sh

shutdown:
	./scripts/shutdown_probe.sh
